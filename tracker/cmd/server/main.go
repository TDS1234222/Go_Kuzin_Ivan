package main

import (
	"database/sql"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"personal-expenses/internal/handlers"
	"personal-expenses/internal/repository"

	_ "modernc.org/sqlite"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func loadEnv(filename string) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			if os.Getenv(key) == "" {
				_ = os.Setenv(key, val)
			}
		}
	}
}

func main() {
	loadEnv(".env")

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "expenses.db"
	}
	sessionSecret := os.Getenv("SESSION_SECRET")
	if sessionSecret == "" {
		sessionSecret = "default-dev-secret"
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatalf("Ошибка подключения к БД: %v", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=WAL;"); err != nil {
		log.Fatalf("Ошибка настройки WAL: %v", err)
	}

	initSQL, err := os.ReadFile(filepath.Join("migrations", "init.sql"))
	if err != nil {
		log.Fatalf("Ошибка чтения файла миграций: %v", err)
	}

	statements := strings.Split(string(initSQL), ";")
	for _, stmt := range statements {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err = db.Exec(stmt); err != nil {
			log.Fatalf("Ошибка выполнения миграции [%s]: %v", stmt, err)
		}
	}

	repo := repository.NewExpenseRepository(db)
	h := handlers.New(repo, sessionSecret)

	authMiddleware := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie("session_id")
			if err != nil {
				http.Redirect(w, r, "/auth", http.StatusSeeOther)
				return
			}
			_, err = repo.GetUserIDBySession(cookie.Value)
			if err != nil {
				http.Redirect(w, r, "/auth", http.StatusSeeOther)
				return
			}
			next(w, r)
		}
	}

	mux := http.NewServeMux()

	fs := http.FileServer(http.Dir(filepath.Join("web", "static")))
	mux.Handle("/static/", http.StripPrefix("/static/", fs))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			h.NotFoundPage(w, r)
			return
		}
		authMiddleware(h.Index)(w, r)
	})
	mux.HandleFunc("/add", authMiddleware(h.AddExpense))
	mux.HandleFunc("/delete", authMiddleware(h.DeleteExpense))
	mux.HandleFunc("/edit", authMiddleware(h.EditPage))
	mux.HandleFunc("/update", authMiddleware(h.UpdateExpense))
	mux.HandleFunc("/stats", authMiddleware(h.StatsPage))
	mux.HandleFunc("/export", authMiddleware(h.ExportCSV))
	mux.HandleFunc("/api/stats/by-category", authMiddleware(h.StatsByCategoryAPI))
	mux.HandleFunc("/api/stats/by-month", authMiddleware(h.StatsByMonthAPI))

	mux.HandleFunc("/auth", h.AuthPage)
	mux.HandleFunc("/register", h.Register)
	mux.HandleFunc("/login", h.Login)
	mux.HandleFunc("/logout", h.Logout)
	mux.HandleFunc("/about", h.About)
	mux.HandleFunc("/ping", h.Ping)

	recoverMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("PANIC: %v", rec)
					h.InternalErrorPage(w, r)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}

	loggingMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			log.Printf("%s %s %d %v", r.Method, r.URL.Path, rec.status, time.Since(start))
		})
	}

	handlerChain := loggingMiddleware(recoverMiddleware(mux))

	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Не удалось занять порт %s: %v", port, err)
	}

	log.Printf("Сервер успешно запущен на http://localhost:%s", port)

	err = http.Serve(ln, handlerChain)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("Критическая ошибка сервера: %v", err)
	}
}