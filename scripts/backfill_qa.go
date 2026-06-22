package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/oniharnantyo/eino-notebook/internal/core/domain/entities"
)

func main() {
	_ = godotenv.Load()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		// Try to build DSN from other env vars if DATABASE_URL is missing
		dbHost := os.Getenv("DB_HOST")
		if dbHost == "" {
			dbHost = "localhost"
		}
		dbPort := os.Getenv("DB_PORT")
		if dbPort == "" {
			dbPort = "5432"
		}
		dbUser := os.Getenv("DB_USER")
		if dbUser == "" {
			dbUser = "postgres"
		}
		dbPass := os.Getenv("DB_PASSWORD")
		if dbPass == "" {
			dbPass = "postgres"
		}
		dbName := os.Getenv("DB_NAME")
		if dbName == "" {
			dbName = "eino_notebook"
		}
		dsn = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", dbUser, dbPass, dbHost, dbPort, dbName)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v", err)
	}
	defer pool.Close()

	fmt.Println("Starting backfill for messages table...")

	rows, err := pool.Query(ctx, "SELECT id, messages FROM messages")
	if err != nil {
		log.Fatalf("Query failed: %v", err)
	}
	defer rows.Close()

	type msgUpdate struct {
		id       string
		question string
		answer   string
	}

	var updates []msgUpdate

	for rows.Next() {
		var id string
		var messagesJSON []byte
		if err := rows.Scan(&id, &messagesJSON); err != nil {
			log.Printf("Scan failed: %v", err)
			continue
		}

		var storedMessages []*entities.StoredMessage
		if err := json.Unmarshal(messagesJSON, &storedMessages); err != nil {
			log.Printf("Unmarshal failed for %s: %v", id, err)
			continue
		}

		var question, answer string
		for _, sm := range storedMessages {
			if sm.Role == "user" && question == "" {
				question = extractText(sm)
			}
			if sm.Role == "assistant" && answer == "" {
				answer = stripThinkTags(extractText(sm))
			}
		}

		updates = append(updates, msgUpdate{id: id, question: question, answer: answer})
	}

	count := 0
	for _, up := range updates {
		_, err := pool.Exec(ctx, "UPDATE messages SET question = $1, answer = $2 WHERE id = $3", up.question, up.answer, up.id)
		if err != nil {
			log.Printf("Update failed for %s: %v", up.id, err)
		} else {
			count++
		}
	}

	fmt.Printf("Successfully backfilled %d out of %d messages\n", count, len(updates))
}

func extractText(sm *entities.StoredMessage) string {
	if str, ok := sm.Content.(string); ok {
		return str
	}
	if structured, ok := sm.Content.(map[string]interface{}); ok {
		if text, ok := structured["text"].(string); ok && text != "" {
			return text
		}
		// Fallback to AssistantGenMultiContent
		if multi, ok := structured["assistant_gen_multi_content"].([]interface{}); ok {
			var parts []string
			for _, p := range multi {
				if partMap, ok := p.(map[string]interface{}); ok {
					if t, ok := partMap["text"].(string); ok && t != "" {
						parts = append(parts, t)
					}
				}
			}
			return strings.Join(parts, "\n")
		}
	}
	return ""
}

func stripThinkTags(text string) string {
	for {
		start := strings.Index(text, "<think>")
		if start == -1 {
			break
		}
		end := strings.Index(text[start:], "</think>")
		if end == -1 {
			text = text[:start]
			break
		}
		text = text[:start] + text[start+end+8:]
	}
	return strings.TrimSpace(text)
}
