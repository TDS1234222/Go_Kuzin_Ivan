package handlers

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"path/filepath"
	"personal-expenses/internal/models"
	"personal-expenses/internal/repository"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type Handler struct {
	repo          *repository.ExpenseRepository
	sessionSecret string
}

func New(repo *repository.ExpenseRepository, sessionSecret string) *Handler {
	return &Handler{
		repo:          repo,
		sessionSecret: sessionSecret,
	}
}

var indexTmpl = template.Must(template.ParseFiles(
	filepath.Join("web", "templates", "layout.html"),
	filepath.Join("web", "templates", "index.html"),
))

var editTmpl = template.Must(template.ParseFiles(
	filepath.Join("web", "templates", "layout.html"),
	filepath.Join("web", "templates", "edit.html"),
))

var authTmpl = template.Must(template.ParseFiles(
	filepath.Join("web", "templates", "layout.html"),
	filepath.Join("web", "templates", "auth.html"),
))

var statsTmpl = template.Must(template.ParseFiles(
	filepath.Join("web", "templates", "layout.html"),
	filepath.Join("web", "templates", "stats.html"),
))

var notFoundTmpl = template.Must(template.ParseFiles(
	filepath.Join("web", "templates", "layout.html"),
	filepath.Join("web", "templates", "404.html"),
))

var serverErrorTmpl = template.Must(template.ParseFiles(
	filepath.Join("web", "templates", "layout.html"),
	filepath.Join("web", "templates", "500.html"),
))

func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func (h *Handler) signSession(rawID string) string {
	mac := hmac.New(sha256.New, []byte(h.sessionSecret))
	mac.Write([]byte(rawID))
	return rawID + "." + hex.EncodeToString(mac.Sum(nil))
}

func (h *Handler) GetUserID(r *http.Request) (int, error) {
	cookie, err := r.Cookie("session_id")
	if err != nil {
		return 0, err
	}
	return h.repo.GetUserIDBySession(cookie.Value)
}

func (h *Handler) NotFoundPage(w http.ResponseWriter, r *http.Request) {
	_, err := h.GetUserID(r)
	w.WriteHeader(http.StatusNotFound)
	data := map[string]interface{}{
		"Title":  "Страница не найдена",
		"IsAuth": err == nil,
	}
	if err := notFoundTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "404 — Страница не найдена", http.StatusNotFound)
	}
}

func (h *Handler) InternalErrorPage(w http.ResponseWriter, r *http.Request) {
	_, err := h.GetUserID(r)
	w.WriteHeader(http.StatusInternalServerError)
	data := map[string]interface{}{
		"Title":  "Ошибка сервера",
		"IsAuth": err == nil,
	}
	if err := serverErrorTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "500 — Внутренняя ошибка сервера", http.StatusInternalServerError)
	}
}

func (h *Handler) Ping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("pong"))
}

func (h *Handler) About(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("Веб-приложение 'Учёт личных трат' — семестровый проект на Go."))
}

func (h *Handler) AuthPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	data := map[string]interface{}{"Title": "Вход / Регистрация"}
	if err := authTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		h.InternalErrorPage(w, r)
	}
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Некорректные данные формы", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")

	if email == "" || password == "" {
		http.Error(w, "Заполните все поля", http.StatusBadRequest)
		return
	}

	hashedPassword, err := hashPassword(password)
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	err = h.repo.CreateUser(email, hashedPassword)
	if err != nil {
		http.Error(w, "Пользователь с таким email уже существует", http.StatusBadRequest)
		return
	}

	http.Redirect(w, r, "/auth", http.StatusSeeOther)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Некорректные данные формы", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")

	user, err := h.repo.GetUserByEmail(email)
	if err != nil {
		http.Error(w, "Неверный email или пароль", http.StatusUnauthorized)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		http.Error(w, "Неверный email или пароль", http.StatusUnauthorized)
		return
	}

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		h.InternalErrorPage(w, r)
		return
	}
	sessionID := h.signSession(hex.EncodeToString(b))

	err = h.repo.CreateSession(sessionID, user.ID)
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    sessionID,
		Path:     "/",
		Expires:  time.Now().Add(24 * time.Hour),
		HttpOnly: true,
	})

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("session_id")
	if err == nil {
		_ = h.repo.DeleteSession(cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})

	http.Redirect(w, r, "/auth", http.StatusSeeOther)
}

func (h *Handler) renderIndexWithError(w http.ResponseWriter, r *http.Request, userID int, errMsg, amountStr, description string, categoryID int, dateStr string) {
	list, err := h.repo.GetAll(userID, 0, "", "")
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	cats, err := h.repo.GetCategories()
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	w.WriteHeader(http.StatusBadRequest)
	data := map[string]interface{}{
		"Title":           "Главная",
		"Expenses":        list,
		"Categories":      cats,
		"IsAuth":          true,
		"Error":           errMsg,
		"FormAmount":      amountStr,
		"FormDescription": description,
		"FormCategoryID":  categoryID,
		"FormDate":        dateStr,
	}

	if err := indexTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		h.InternalErrorPage(w, r)
	}
}

func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Redirect(w, r, "/auth", http.StatusSeeOther)
		return
	}

	catIDStr := r.URL.Query().Get("category_id")
	dateFrom := r.URL.Query().Get("date_from")
	dateTo := r.URL.Query().Get("date_to")

	var catID int
	if catIDStr != "" {
		catID, _ = strconv.Atoi(catIDStr)
	}

	list, err := h.repo.GetAll(userID, catID, dateFrom, dateTo)
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	cats, err := h.repo.GetCategories()
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	data := map[string]interface{}{
		"Title":             "Главная",
		"Expenses":          list,
		"Categories":        cats,
		"CurrentCategoryID": catID,
		"CurrentDateFrom":   dateFrom,
		"CurrentDateTo":     dateTo,
		"IsAuth":            true,
	}

	if err := indexTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		h.InternalErrorPage(w, r)
	}
}

func (h *Handler) AddExpense(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Redirect(w, r, "/auth", http.StatusSeeOther)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Некорректные данные формы", http.StatusBadRequest)
		return
	}

	amountStr := strings.TrimSpace(r.FormValue("amount"))
	description := strings.TrimSpace(r.FormValue("description"))
	categoryIDStr := r.FormValue("category_id")
	dateStr := r.FormValue("date")
	categoryID, _ := strconv.Atoi(categoryIDStr)

	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil || amount <= 0 {
		h.renderIndexWithError(w, r, userID, "Сумма должна быть положительным числом", amountStr, description, categoryID, dateStr)
		return
	}

	if description == "" {
		h.renderIndexWithError(w, r, userID, "Описание не может быть пустым", amountStr, description, categoryID, dateStr)
		return
	}

	if categoryID <= 0 {
		h.renderIndexWithError(w, r, userID, "Выберите категорию расхода", amountStr, description, categoryID, dateStr)
		return
	}

	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		h.renderIndexWithError(w, r, userID, "Укажите корректную дату", amountStr, description, categoryID, dateStr)
		return
	}

	err = h.repo.Create(models.Expense{
		UserID:      userID,
		CategoryID:  categoryID,
		Amount:      amount,
		Description: description,
		Date:        date,
	})
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) DeleteExpense(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Redirect(w, r, "/auth", http.StatusSeeOther)
		return
	}

	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Некорректный ID", http.StatusBadRequest)
		return
	}

	err = h.repo.Delete(id, userID)
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) EditPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Redirect(w, r, "/auth", http.StatusSeeOther)
		return
	}

	idStr := r.URL.Query().Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		h.NotFoundPage(w, r)
		return
	}

	exp, err := h.repo.GetByID(id, userID)
	if err != nil {
		h.NotFoundPage(w, r)
		return
	}

	cats, err := h.repo.GetCategories()
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	data := map[string]interface{}{
		"Title":      "Редактирование",
		"Expense":    exp,
		"Categories": cats,
		"IsAuth":     true,
	}

	if err := editTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		h.InternalErrorPage(w, r)
	}
}

func (h *Handler) renderEditWithError(w http.ResponseWriter, r *http.Request, userID, id int, errMsg, amountStr, description string, categoryID int, dateStr string) {
	exp, err := h.repo.GetByID(id, userID)
	if err != nil {
		h.NotFoundPage(w, r)
		return
	}

	if categoryID > 0 {
		exp.CategoryID = categoryID
	}

	cats, err := h.repo.GetCategories()
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	w.WriteHeader(http.StatusBadRequest)
	data := map[string]interface{}{
		"Title":           "Редактирование",
		"Expense":         exp,
		"Categories":      cats,
		"IsAuth":          true,
		"Error":           errMsg,
		"FormAmount":      amountStr,
		"FormDescription": description,
		"FormDate":        dateStr,
	}

	if err := editTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		h.InternalErrorPage(w, r)
	}
}

func (h *Handler) UpdateExpense(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Redirect(w, r, "/auth", http.StatusSeeOther)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Некорректные данные формы", http.StatusBadRequest)
		return
	}

	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Некорректный ID", http.StatusBadRequest)
		return
	}

	amountStr := strings.TrimSpace(r.FormValue("amount"))
	description := strings.TrimSpace(r.FormValue("description"))
	categoryIDStr := r.FormValue("category_id")
	dateStr := r.FormValue("date")
	categoryID, _ := strconv.Atoi(categoryIDStr)

	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil || amount <= 0 {
		h.renderEditWithError(w, r, userID, id, "Сумма должна быть положительным числом", amountStr, description, categoryID, dateStr)
		return
	}

	if description == "" {
		h.renderEditWithError(w, r, userID, id, "Описание не может быть пустым", amountStr, description, categoryID, dateStr)
		return
	}

	if categoryID <= 0 {
		h.renderEditWithError(w, r, userID, id, "Выберите категорию расхода", amountStr, description, categoryID, dateStr)
		return
	}

	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		h.renderEditWithError(w, r, userID, id, "Укажите корректную дату", amountStr, description, categoryID, dateStr)
		return
	}

	err = h.repo.Update(models.Expense{
		ID:          id,
		UserID:      userID,
		CategoryID:  categoryID,
		Amount:      amount,
		Description: description,
		Date:        date,
	})
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) StatsPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	data := map[string]interface{}{
		"Title":       "Статистика",
		"IsAuth":      true,
		"CurrentYear": time.Now().Format("2006"),
	}

	if err := statsTmpl.ExecuteTemplate(w, "layout", data); err != nil {
		h.InternalErrorPage(w, r)
	}
}

func (h *Handler) StatsByCategoryAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Error(w, "Не авторизован", http.StatusUnauthorized)
		return
	}

	dateFrom := r.URL.Query().Get("date_from")
	dateTo := r.URL.Query().Get("date_to")

	stats, err := h.repo.GetStatsByCategory(userID, dateFrom, dateTo)
	if err != nil {
		http.Error(w, "Ошибка получения статистики", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		http.Error(w, "Ошибка кодирования JSON", http.StatusInternalServerError)
	}
}

func (h *Handler) StatsByMonthAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Error(w, "Не авторизован", http.StatusUnauthorized)
		return
	}

	year := r.URL.Query().Get("year")

	stats, err := h.repo.GetStatsByMonth(userID, year)
	if err != nil {
		http.Error(w, "Ошибка получения статистики", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		http.Error(w, "Ошибка кодирования JSON", http.StatusInternalServerError)
	}
}

func (h *Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	userID, err := h.GetUserID(r)
	if err != nil {
		http.Redirect(w, r, "/auth", http.StatusSeeOther)
		return
	}

	expenses, err := h.repo.GetAll(userID, 0, "", "")
	if err != nil {
		h.InternalErrorPage(w, r)
		return
	}

	filename := fmt.Sprintf("expenses_%s.csv", time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))

	_, _ = w.Write([]byte("\xEF\xBB\xBF"))

	writer := csv.NewWriter(w)
	writer.Comma = ';'

	_ = writer.Write([]string{"ID", "Дата", "Категория", "Описание", "Сумма"})

	for _, exp := range expenses {
		row := []string{
			strconv.Itoa(exp.ID),
			exp.Date.Format("2006-01-02"),
			exp.CategoryName,
			exp.Description,
			fmt.Sprintf("%.2f", exp.Amount),
		}
		_ = writer.Write(row)
	}

	writer.Flush()
}