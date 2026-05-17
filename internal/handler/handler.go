package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rag-assistant/internal/db"
	"rag-assistant/internal/llm"
	"rag-assistant/internal/tfidf"
)

type Handler struct {
	Store       *db.Store
	VectorIndex *tfidf.VectorIndex
	LLMClient   *llm.Client
}

func NewHandler(store *db.Store, vi *tfidf.VectorIndex, llmClient *llm.Client) *Handler {
	return &Handler{
		Store:       store,
		VectorIndex: vi,
		LLMClient:   llmClient,
	}
}

func (h *Handler) InitFromDB() error {
	paragraphs, err := h.Store.GetAllParagraphs()
	if err != nil {
		return err
	}
	for _, p := range paragraphs {
		h.VectorIndex.AddParagraph(p.ID, p.DocumentID, p.Content)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (h *Handler) UploadDocument(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	if err := r.ParseMultipartForm(50 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "file too large")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "no file uploaded")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".txt" && ext != ".md" && ext != ".markdown" {
		writeError(w, http.StatusBadRequest, "only .txt and .md files are allowed")
		return
	}

	content, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read file")
		return
	}

	doc, paragraphs, err := h.Store.AddDocument(header.Filename, string(content))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	for _, p := range paragraphs {
		h.VectorIndex.AddParagraph(p.ID, p.DocumentID, p.Content)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"document":   doc,
		"paragraphs": paragraphs,
	})
}

func (h *Handler) ListDocuments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	docs, err := h.Store.GetDocuments()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, docs)
}

func (h *Handler) DeleteDocument(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/api/documents/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid document id")
		return
	}

	if err := h.Store.DeleteDocument(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	h.VectorIndex.RemoveByDocument(id)

	writeJSON(w, http.StatusOK, map[string]string{"message": "document deleted"})
}

func (h *Handler) GetStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	docCount, paraCount, totalWords, err := h.Store.GetStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"documents":     docCount,
		"paragraphs":    paraCount,
		"total_words":   totalWords,
		"vocab_size":    h.VectorIndex.VocabSize(),
		"indexed_paras": h.VectorIndex.Size(),
	})
}

type ChatRequest struct {
	Question       string        `json:"question"`
	ConversationID int64         `json:"conversation_id,omitempty"`
	TopK           int           `json:"top_k,omitempty"`
	History        []llm.Message `json:"history,omitempty"`
}

type ChatResponse struct {
	Answer         string                `json:"answer"`
	Context        []tfidf.SearchResult `json:"context"`
	ConversationID int64                 `json:"conversation_id"`
}

func (h *Handler) Chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Question == "" {
		writeError(w, http.StatusBadRequest, "question is required")
		return
	}

	topK := req.TopK
	if topK <= 0 {
		topK = 5
	}

	results := h.VectorIndex.Search(req.Question, topK)

	var context []string
	for _, r := range results {
		context = append(context, r.Content)
	}

	var history []llm.Message
	if req.ConversationID > 0 {
		msgs, err := h.Store.GetMessages(req.ConversationID)
		if err == nil {
			for _, m := range msgs {
				history = append(history, llm.Message{
					Role:    m.Role,
					Content: m.Content,
				})
			}
		}
	} else {
		history = req.History
	}

	var answer string
	if h.LLMClient != nil && h.LLMClient.APIKey != "" {
		var err error
		answer, err = h.LLMClient.Chat(req.Question, context, history)
		if err != nil {
			answer = fmt.Sprintf("[LLM调用失败: %s]\n\n基于检索到的上下文，可能的相关信息：\n", err.Error())
			for i, c := range context {
				answer += fmt.Sprintf("[%d] %s\n", i+1, c)
			}
		}
	} else {
		answer = "[未配置LLM API Key，仅返回检索结果]\n\n检索到的相关段落：\n"
		for i, c := range context {
			answer += fmt.Sprintf("[%d] %s\n\n", i+1, c)
		}
	}

	convID := req.ConversationID
	if convID == 0 {
		title := req.Question
		if len(title) > 50 {
			title = title[:50] + "..."
		}
		conv, err := h.Store.CreateConversation(title)
		if err == nil {
			convID = conv.ID
		}
	}

	if convID > 0 {
		h.Store.AddMessage(convID, "user", req.Question)
		h.Store.AddMessage(convID, "assistant", answer)
	}

	writeJSON(w, http.StatusOK, ChatResponse{
		Answer:         answer,
		Context:        results,
		ConversationID: convID,
	})
}

func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Query string `json:"query"`
		TopK  int    `json:"top_k"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Query == "" {
		writeError(w, http.StatusBadRequest, "query is required")
		return
	}

	topK := req.TopK
	if topK <= 0 {
		topK = 5
	}

	results := h.VectorIndex.Search(req.Query, topK)
	writeJSON(w, http.StatusOK, results)
}

func (h *Handler) ListConversations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	convs, err := h.Store.GetConversations()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, convs)
}

func (h *Handler) GetConversationMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/api/conversations/")
	idStr = strings.TrimSuffix(idStr, "/messages")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	msgs, err := h.Store.GetMessages(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

func (h *Handler) DeleteConversation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/api/conversations/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	if err := h.Store.DeleteConversation(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "conversation deleted"})
}

func ServeStatic(w http.ResponseWriter, r *http.Request, staticDir string) {
	path := r.URL.Path
	if path == "/" {
		path = "/index.html"
	}

	fullPath := filepath.Join(staticDir, path)
	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		http.NotFound(w, r)
		return
	}

	http.ServeFile(w, r, fullPath)
}

func (h *Handler) LoggingMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		fmt.Printf("[%s] %s %s %s\n",
			start.Format("2006-01-02 15:04:05"),
			r.Method,
			r.URL.Path,
			time.Since(start),
		)
		next(w, r)
	}
}
