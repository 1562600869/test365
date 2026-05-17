package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"rag-assistant/internal/db"
	"rag-assistant/internal/handler"
	"rag-assistant/internal/llm"
	"rag-assistant/internal/tfidf"
)

func main() {
	apiKey := flag.String("api-key", "", "OpenAI API key")
	baseURL := flag.String("base-url", "https://api.openai.com/v1", "OpenAI API base URL")
	model := flag.String("model", "gpt-3.5-turbo", "LLM model name")
	dbPath := flag.String("db", "./knowledge.db", "SQLite database path")
	addr := flag.String("addr", ":8080", "HTTP server address")
	staticDir := flag.String("static", "./static", "Static files directory")
	flag.Parse()

	store, err := db.NewStore(*dbPath)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer store.Close()

	vi := tfidf.NewVectorIndex()

	var llmClient *llm.Client
	if *apiKey != "" {
		llmClient = llm.NewClient(*apiKey).
			WithBaseURL(*baseURL).
			WithModel(*model)
	} else {
		fmt.Println("Warning: No API key provided. Running in retrieval-only mode.")
	}

	h := handler.NewHandler(store, vi, llmClient)
	if err := h.InitFromDB(); err != nil {
		log.Fatalf("Failed to initialize vector index: %v", err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/api/") {
			handler.ServeStatic(w, r, *staticDir)
			return
		}
		if r.URL.Path == "/" {
			http.ServeFile(w, r, filepath.Join(*staticDir, "index.html"))
			return
		}
		http.NotFound(w, r)
	})

	mux.HandleFunc("/api/upload", h.LoggingMiddleware(h.UploadDocument))
	mux.HandleFunc("/api/documents", h.LoggingMiddleware(h.ListDocuments))
	mux.HandleFunc("/api/documents/", h.LoggingMiddleware(h.DeleteDocument))
	mux.HandleFunc("/api/stats", h.LoggingMiddleware(h.GetStats))
	mux.HandleFunc("/api/chat", h.LoggingMiddleware(h.Chat))
	mux.HandleFunc("/api/search", h.LoggingMiddleware(h.Search))
	mux.HandleFunc("/api/conversations", h.LoggingMiddleware(h.ListConversations))
	mux.HandleFunc("/api/conversations/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/messages") {
			h.LoggingMiddleware(h.GetConversationMessages)(w, r)
		} else {
			h.LoggingMiddleware(h.DeleteConversation)(w, r)
		}
	})

	fmt.Printf("RAG Assistant Server starting on %s\n", *addr)
	fmt.Printf("Database: %s\n", *dbPath)
	if llmClient != nil {
		fmt.Printf("LLM: %s @ %s\n", *model, *baseURL)
	} else {
		fmt.Println("LLM: Disabled (retrieval-only mode)")
	}
	fmt.Printf("Static files: %s\n", *staticDir)
	fmt.Println("Press Ctrl+C to stop")

	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}

func getStaticDir() string {
	ex, err := os.Executable()
	if err != nil {
		return "./static"
	}
	return filepath.Join(filepath.Dir(ex), "static")
}
