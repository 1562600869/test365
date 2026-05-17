package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Document struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type Paragraph struct {
	ID         int64  `json:"id"`
	DocumentID int64  `json:"document_id"`
	Content    string `json:"content"`
	WordCount  int    `json:"word_count"`
}

type Conversation struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
}

type Message struct {
	ID             int64     `json:"id"`
	ConversationID int64     `json:"conversation_id"`
	Role           string    `json:"role"`
	Content        string    `json:"content"`
	CreatedAt      time.Time `json:"created_at"`
}

type Store struct {
	db *sql.DB
}

func NewStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}

	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		db.Close()
		return nil, err
	}

	if err := initSchema(db); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func initSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS documents (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT NOT NULL,
		content TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS paragraphs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		document_id INTEGER NOT NULL,
		content TEXT NOT NULL,
		word_count INTEGER NOT NULL DEFAULT 0,
		FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS conversations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		conversation_id INTEGER NOT NULL,
		role TEXT NOT NULL,
		content TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_paragraphs_document_id ON paragraphs(document_id);
	CREATE INDEX IF NOT EXISTS idx_messages_conversation_id ON messages(conversation_id);
	`
	_, err := db.Exec(schema)
	return err
}

func (s *Store) AddDocument(title, content string) (*Document, []Paragraph, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()

	res, err := tx.Exec("INSERT INTO documents (title, content) VALUES (?, ?)", title, content)
	if err != nil {
		return nil, nil, err
	}

	docID, err := res.LastInsertId()
	if err != nil {
		return nil, nil, err
	}

	paragraphs := splitParagraphs(content)
	var savedParagraphs []Paragraph

	for _, p := range paragraphs {
		wordCount := len(strings.Fields(p))
		res, err := tx.Exec("INSERT INTO paragraphs (document_id, content, word_count) VALUES (?, ?, ?)",
			docID, p, wordCount)
		if err != nil {
			return nil, nil, err
		}
		paraID, _ := res.LastInsertId()
		savedParagraphs = append(savedParagraphs, Paragraph{
			ID:         paraID,
			DocumentID: docID,
			Content:    p,
			WordCount:  wordCount,
		})
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}

	return &Document{
		ID:        docID,
		Title:     title,
		Content:   content,
		CreatedAt: time.Now(),
	}, savedParagraphs, nil
}

func splitParagraphs(content string) []string {
	raw := strings.Split(content, "\n\n")
	var paragraphs []string
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			paragraphs = append(paragraphs, p)
		}
	}
	if len(paragraphs) == 0 && strings.TrimSpace(content) != "" {
		paragraphs = append(paragraphs, strings.TrimSpace(content))
	}
	return paragraphs
}

func (s *Store) GetDocuments() ([]Document, error) {
	rows, err := s.db.Query("SELECT id, title, content, created_at FROM documents ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []Document
	for rows.Next() {
		var d Document
		if err := rows.Scan(&d.ID, &d.Title, &d.Content, &d.CreatedAt); err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	return docs, nil
}

func (s *Store) DeleteDocument(id int64) error {
	_, err := s.db.Exec("DELETE FROM documents WHERE id = ?", id)
	return err
}

func (s *Store) GetAllParagraphs() ([]Paragraph, error) {
	rows, err := s.db.Query("SELECT id, document_id, content, word_count FROM paragraphs")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var paras []Paragraph
	for rows.Next() {
		var p Paragraph
		if err := rows.Scan(&p.ID, &p.DocumentID, &p.Content, &p.WordCount); err != nil {
			return nil, err
		}
		paras = append(paras, p)
	}
	return paras, nil
}

func (s *Store) GetStats() (docCount int, paraCount int, totalWords int, err error) {
	row := s.db.QueryRow("SELECT COUNT(*) FROM documents")
	if err := row.Scan(&docCount); err != nil {
		return 0, 0, 0, err
	}

	row = s.db.QueryRow("SELECT COUNT(*) FROM paragraphs")
	if err := row.Scan(&paraCount); err != nil {
		return 0, 0, 0, err
	}

	row = s.db.QueryRow("SELECT COALESCE(SUM(word_count), 0) FROM paragraphs")
	if err := row.Scan(&totalWords); err != nil {
		return 0, 0, 0, err
	}

	return docCount, paraCount, totalWords, nil
}

func (s *Store) CreateConversation(title string) (*Conversation, error) {
	res, err := s.db.Exec("INSERT INTO conversations (title) VALUES (?)", title)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Conversation{
		ID:        id,
		Title:     title,
		CreatedAt: time.Now(),
	}, nil
}

func (s *Store) GetConversations() ([]Conversation, error) {
	rows, err := s.db.Query("SELECT id, title, created_at FROM conversations ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var convs []Conversation
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.Title, &c.CreatedAt); err != nil {
			return nil, err
		}
		convs = append(convs, c)
	}
	return convs, nil
}

func (s *Store) AddMessage(conversationID int64, role, content string) (*Message, error) {
	res, err := s.db.Exec("INSERT INTO messages (conversation_id, role, content) VALUES (?, ?, ?)",
		conversationID, role, content)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Message{
		ID:             id,
		ConversationID: conversationID,
		Role:           role,
		Content:        content,
		CreatedAt:      time.Now(),
	}, nil
}

func (s *Store) GetMessages(conversationID int64) ([]Message, error) {
	rows, err := s.db.Query("SELECT id, conversation_id, role, content, created_at FROM messages WHERE conversation_id = ? ORDER BY created_at ASC", conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var msgs []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	return msgs, nil
}

func (s *Store) DeleteConversation(id int64) error {
	_, err := s.db.Exec("DELETE FROM conversations WHERE id = ?", id)
	return err
}

func (s *Store) GetParagraphsByDocID(docID int64) ([]Paragraph, error) {
	rows, err := s.db.Query("SELECT id, document_id, content, word_count FROM paragraphs WHERE document_id = ?", docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var paras []Paragraph
	for rows.Next() {
		var p Paragraph
		if err := rows.Scan(&p.ID, &p.DocumentID, &p.Content, &p.WordCount); err != nil {
			return nil, err
		}
		paras = append(paras, p)
	}
	return paras, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) String() string {
	return fmt.Sprintf("SQLite Store")
}
