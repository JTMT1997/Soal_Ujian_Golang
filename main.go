package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

type Question struct {
	ID       int
	Question string
	A        string
	B        string
	C        string
	D        string
	Correct  string
}

type Result struct {
	Score     int
	CreatedAt string
}

type User struct {
	ID       int
	Username string
	Password string
	Role     string // "admin" atau "user"
}

var db *sql.DB

var tmpl *template.Template

// var tmpl = template.Must(template.New("").Funcs(template.FuncMap{
// 	"add1": func(i int) int { return i + 1 },
// }).ParseGlob("templates/**/*.html")) // **penting: include semua subfolder**

func main() {
	var err error

	dsn := "root:@tcp(127.0.0.1:3306)/ujian_db"
	db, err = sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal(err)
	}

	tmpl = template.Must(template.New("").Funcs(template.FuncMap{
		"add1": func(i int) int {
			return i + 1
		},
	}).ParseGlob("templates/*.html"))

	fs := http.FileServer(http.Dir("./static"))
	http.Handle("/static/", http.StripPrefix("/static/", fs))
	http.HandleFunc("/login", loginHandler)
	http.HandleFunc("/register", registerHandler)
	http.HandleFunc("/logout", logoutHandler)

	// User pages
	http.HandleFunc("/", userMiddleware(indexHandler))
	http.HandleFunc("/exam", userMiddleware(examHandler))
	http.HandleFunc("/result", userMiddleware(resultHandler))
	http.HandleFunc("/history", userMiddleware(historyHandler))

	// Admin pages
	http.HandleFunc("/admin/dashboard", adminMiddleware(adminDashboard))
	http.HandleFunc("/admin/users", adminMiddleware(adminUsers))
	http.HandleFunc("/admin/users/edit/", adminMiddleware(adminUsersEdit))     // edit pakai prefix
	http.HandleFunc("/admin/users/delete/", adminMiddleware(adminUsersDelete)) // delete pakai prefix

	http.HandleFunc("/admin/hasil", adminMiddleware(adminResultsHandler))
	http.HandleFunc("/admin/questions", adminMiddleware(adminQuestionsHandler))
	http.HandleFunc("/admin/questions/add", adminMiddleware(adminQuestionsAddHandler))
	http.HandleFunc("/admin/questions/edit/", adminMiddleware(adminQuestionsEditHandler)) // pake prefix
	http.HandleFunc("/admin/questions/delete/", adminMiddleware(adminQuestionsDeleteHandler))
	fmt.Println("Server running at http://localhost:8080")
	http.ListenAndServe(":8080", nil)
}

func registerHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		username := r.FormValue("username")
		password := r.FormValue("password")

		hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)

		_, err := db.Exec("INSERT INTO users (username, password) VALUES (?, ?)", username, hash)
		if err != nil {
			tmpl.ExecuteTemplate(w, "register.html", "User sudah ada")
			return
		}

		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	tmpl.ExecuteTemplate(w, "register.html", nil)
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		username := r.FormValue("username")
		password := r.FormValue("password")

		var user User
		var hashedPassword string

		err := db.QueryRow(
			"SELECT id, username, password, role FROM users WHERE username=?",
			username,
		).Scan(&user.ID, &user.Username, &hashedPassword, &user.Role)

		if err != nil {
			tmpl.ExecuteTemplate(w, "login.html", "Login gagal")
			return
		}

		err = bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password))
		if err != nil {
			tmpl.ExecuteTemplate(w, "login.html", "Password salah")
			return
		}

		http.SetCookie(w, &http.Cookie{
			Name:     "user_id",
			Value:    strconv.Itoa(user.ID),
			Path:     "/",
			HttpOnly: true,
		})

		http.SetCookie(w, &http.Cookie{
			Name:     "role",
			Value:    user.Role,
			Path:     "/",
			HttpOnly: true,
		})

		if user.Role == "admin" {
			http.Redirect(w, r, "/admin/dashboard", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/", http.StatusSeeOther)
		}
		return
	}

	tmpl.ExecuteTemplate(w, "login.html", nil)
}
func adminResultsHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(`
		SELECT users.username, results.score, results.total_questions, results.created_at
		FROM results
		JOIN users ON results.user_id = users.id
		ORDER BY results.created_at DESC
	`)
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type ResultData struct {
		Username   string
		Score      int
		Total      int
		Percentage float64
		Date       string
	}

	var results []ResultData

	for rows.Next() {
		var r ResultData
		var createdAtRaw []byte // <- Scan sebagai []byte
		if err := rows.Scan(&r.Username, &r.Score, &r.Total, &createdAtRaw); err != nil {
			http.Error(w, "Error membaca data: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Konversi []byte ke string, lalu parse ke time.Time
		createdAtStr := string(createdAtRaw)
		t, err := time.Parse("2006-01-02 15:04:05", createdAtStr)
		if err != nil {
			// Kalau gagal parse, pakai string langsung
			r.Date = createdAtStr
		} else {
			r.Date = t.Format("02-01-2006 15:04") // format yang kamu mau
		}

		if r.Total > 0 {
			r.Percentage = float64(r.Score) / float64(r.Total) * 100
		} else {
			r.Percentage = 0
		}
		results = append(results, r)
	}

	if err := rows.Err(); err != nil {
		http.Error(w, "Error setelah membaca rows: "+err.Error(), http.StatusInternalServerError)
		return
	}

	err = tmpl.ExecuteTemplate(w, "admin/hasil.html", results)
	if err != nil {
		http.Error(w, "Gagal menampilkan hasil: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

// Middleware untuk admin
func adminMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("role")
		if err != nil || cookie.Value != "admin" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	}
}

// Middleware untuk user biasa
func userMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("role")
		if err != nil || cookie.Value != "user" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	}
}

// Handler lihat semua soal
func adminQuestionsHandler(w http.ResponseWriter, r *http.Request) {
	// Ambil semua soal dari database
	rows, err := db.Query("SELECT id, question, a, b, c, d, correct FROM questions")
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var questions []Question

	for rows.Next() {
		var q Question
		if err := rows.Scan(&q.ID, &q.Question, &q.A, &q.B, &q.C, &q.D, &q.Correct); err != nil {
			http.Error(w, "Error membaca data soal: "+err.Error(), http.StatusInternalServerError)
			return
		}
		questions = append(questions, q)
	}

	// Cek error setelah iterasi
	if err := rows.Err(); err != nil {
		http.Error(w, "Error setelah membaca rows: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Render template dan cek error
	err = tmpl.ExecuteTemplate(w, "admin/questions.html", questions)
	if err != nil {
		http.Error(w, "Gagal menampilkan halaman soal: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

// Handler tambah soal
func adminQuestionsAddHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		q := r.FormValue("question")
		a := r.FormValue("a")
		b := r.FormValue("b")
		c := r.FormValue("c")
		d := r.FormValue("d")
		correct := r.FormValue("correct")

		_, err := db.Exec(
			"INSERT INTO questions (question,a,b,c,d,correct) VALUES (?,?,?,?,?,?)",
			q, a, b, c, d, correct,
		)
		if err != nil {
			http.Error(w, "Gagal menambahkan soal: "+err.Error(), http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/admin/questions", http.StatusSeeOther)
		return
	}

	// Render template untuk form tambah soal
	err := tmpl.ExecuteTemplate(w, "admin/questions_add.html", nil)
	if err != nil {
		http.Error(w, "Gagal menampilkan halaman tambah soal: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

// Handler edit soal
func adminQuestionsEditHandler(w http.ResponseWriter, r *http.Request) {
	// Ambil ID dari URL
	idStr := strings.TrimPrefix(r.URL.Path, "/admin/questions/edit/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "ID soal tidak valid", http.StatusBadRequest)
		return
	}

	if r.Method == "POST" {
		q := r.FormValue("question")
		a := r.FormValue("a")
		b := r.FormValue("b")
		c := r.FormValue("c")
		d := r.FormValue("d")
		correct := r.FormValue("correct")

		_, err := db.Exec(
			"UPDATE questions SET question=?, a=?, b=?, c=?, d=?, correct=? WHERE id=?",
			q, a, b, c, d, correct, id,
		)
		if err != nil {
			http.Error(w, "Gagal mengupdate soal: "+err.Error(), http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/admin/questions", http.StatusSeeOther)
		return
	}

	// Ambil data soal dari database
	var question Question
	err = db.QueryRow(
		"SELECT id, question, a, b, c, d, correct FROM questions WHERE id=?",
		id,
	).Scan(&question.ID, &question.Question, &question.A, &question.B, &question.C, &question.D, &question.Correct)

	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Soal tidak ditemukan", http.StatusNotFound)
		} else {
			http.Error(w, "Gagal mengambil data soal: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	// Render template edit soal
	err = tmpl.ExecuteTemplate(w, "admin/questions_edit.html", question)
	if err != nil {
		http.Error(w, "Gagal menampilkan halaman edit soal: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

// Handler hapus soal
func adminQuestionsDeleteHandler(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/admin/questions/delete/")
	id, _ := strconv.Atoi(idStr)
	db.Exec("DELETE FROM questions WHERE id=?", id)
	http.Redirect(w, r, "/admin/questions", http.StatusSeeOther)
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	cookie := http.Cookie{
		Name:   "user_id",
		Value:  "",
		MaxAge: -1,
		Path:   "/",
	}
	http.SetCookie(w, &cookie)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func adminDashboard(w http.ResponseWriter, r *http.Request) {
	data := map[string]interface{}{
		"Title":   "Admin Dashboard",
		"IsAdmin": true,
		"Message": "Selamat datang di dashboard admin!",
	}

	err := tmpl.ExecuteTemplate(w, "admin/dashboard.html", data)
	if err != nil {
		http.Error(w, "Gagal menampilkan dashboard admin: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

func adminUsers(w http.ResponseWriter, r *http.Request) {
	// Ambil semua users dari database
	rows, err := db.Query("SELECT id, username, role FROM users")
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var users []User

	for rows.Next() {
		var u User
		err := rows.Scan(&u.ID, &u.Username, &u.Role)
		if err != nil {
			http.Error(w, "Error membaca data user: "+err.Error(), http.StatusInternalServerError)
			return
		}
		users = append(users, u)
	}

	// Cek error setelah rows selesai
	if err := rows.Err(); err != nil {
		http.Error(w, "Error setelah membaca rows: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Render template dan cek error
	err = tmpl.ExecuteTemplate(w, "admin/users.html", users)
	if err != nil {
		http.Error(w, "Gagal menampilkan halaman users: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

func adminUsersEdit(w http.ResponseWriter, r *http.Request) {
	// Ambil ID dari URL
	idStr := strings.TrimPrefix(r.URL.Path, "/admin/users/edit/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "ID user tidak valid", http.StatusBadRequest)
		return
	}

	if r.Method == "POST" {
		username := r.FormValue("username")
		role := r.FormValue("role")

		_, err := db.Exec("UPDATE users SET username=?, role=? WHERE id=?", username, role, id)
		if err != nil {
			http.Error(w, "Gagal update user: "+err.Error(), http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
		return
	}

	// Ambil data user saat ini
	var u User
	err = db.QueryRow("SELECT id, username, role FROM users WHERE id=?", id).
		Scan(&u.ID, &u.Username, &u.Role)
	if err != nil {
		http.Error(w, "User tidak ditemukan", http.StatusNotFound)
		return
	}

	tmpl.ExecuteTemplate(w, "admin/users_edit.html", u)
}

// func adminUsersDelete(w http.ResponseWriter, r *http.Request) {
// 	idStr := strings.TrimPrefix(r.URL.Path, "/admin/users/delete/")
// 	id, err := strconv.Atoi(idStr)
// 	if err != nil {
// 		http.Error(w, "ID user tidak valid", http.StatusBadRequest)
// 		return
// 	}

// 	_, err = db.Exec("DELETE FROM users WHERE id=?", id)
// 	if err != nil {
// 		http.Error(w, "Gagal menghapus user: "+err.Error(), http.StatusInternalServerError)
// 		return
// 	}

// 	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
// }

func adminUsersDelete(w http.ResponseWriter, r *http.Request) {
	// Ambil ID dari URL
	idStr := strings.TrimPrefix(r.URL.Path, "/admin/users/delete/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "ID user tidak valid", http.StatusBadRequest)
		return
	}

	// Cek role user
	var role string
	err = db.QueryRow("SELECT role FROM users WHERE id=?", id).Scan(&role)
	if err != nil {
		http.Error(w, "User tidak ditemukan", http.StatusNotFound)
		return
	}

	// Jika user adalah admin, jangan hapus
	if role == "admin" {
		http.Error(w, "User dengan role admin tidak dapat dihapus", http.StatusForbidden)
		return
	}

	// Hapus user
	_, err = db.Exec("DELETE FROM users WHERE id=?", id)
	if err != nil {
		http.Error(w, "Gagal menghapus user: "+err.Error(), http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func authMiddleware(roleRequired string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("role")
		if err != nil || cookie.Value != roleRequired {
			// Jika role tidak sesuai, redirect ke login
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		// Role sesuai, lanjut ke handler berikutnya
		next.ServeHTTP(w, r)
	}
}

func getUserID(r *http.Request) int {
	cookie, _ := r.Cookie("user_id")
	id, _ := strconv.Atoi(cookie.Value)
	return id
}

func indexHandler(w http.ResponseWriter, r *http.Request) {
	tmpl.ExecuteTemplate(w, "index.html", nil)
}

func examHandler(w http.ResponseWriter, r *http.Request) {
	// Ambil semua soal dari database
	rows, err := db.Query("SELECT id, question, a, b, c, d, correct FROM questions")
	if err != nil {
		http.Error(w, "Gagal mengambil soal: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var questions []Question

	for rows.Next() {
		var q Question
		err := rows.Scan(&q.ID, &q.Question, &q.A, &q.B, &q.C, &q.D, &q.Correct)
		if err != nil {
			http.Error(w, "Kesalahan scan data soal: "+err.Error(), http.StatusInternalServerError)
			return
		}
		questions = append(questions, q)
	}

	// Render template exam.html
	err = tmpl.ExecuteTemplate(w, "exam.html", map[string]interface{}{
		"Title":      "Ujian ",
		"Questions":  questions,
		"IsLoggedIn": true, // set true kalau user sudah login
	})
	if err != nil {
		http.Error(w, "Gagal menampilkan halaman ujian: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

func resultHandler(w http.ResponseWriter, r *http.Request) {
	// Parse form
	err := r.ParseForm()
	if err != nil {
		http.Error(w, "Gagal memproses form: "+err.Error(), http.StatusInternalServerError)
		return
	}

	score := 0
	total := 0

	// Ambil id dan jawaban benar dari database
	rows, err := db.Query("SELECT id, correct FROM questions")
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id int
		var correct string
		err := rows.Scan(&id, &correct)
		if err != nil {
			http.Error(w, "Kesalahan membaca soal: "+err.Error(), http.StatusInternalServerError)
			return
		}

		total++

		// Ambil jawaban user
		answer := r.FormValue(fmt.Sprintf("question_%d", id))

		// Convert jawaban user ke lowercase agar cocok dengan DB
		if strings.ToLower(answer) == strings.ToLower(correct) {
			score++
		}
	}

	// Ambil userID sesuai login
	userID := getUserID(r)

	// Simpan hasil ke database
	_, err = db.Exec(
		"INSERT INTO results (user_id, score, total_questions) VALUES (?, ?, ?)",
		userID, score, total,
	)
	if err != nil {
		http.Error(w, "Gagal menyimpan nilai: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Kirim hasil ke template
	data := map[string]interface{}{
		"Score": score,
		"Total": total,
	}

	err = tmpl.ExecuteTemplate(w, "result.html", data)
	if err != nil {
		http.Error(w, "Gagal menampilkan hasil: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

func historyHandler(w http.ResponseWriter, r *http.Request) {
	userID := getUserID(r)

	// Query hasil
	rows, err := db.Query(`
		SELECT id, user_id, score, total_questions, created_at
		FROM results
		WHERE user_id = ?
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		log.Println("DB query error:", err)
		return
	}
	defer rows.Close()

	// Struct untuk template
	type History struct {
		ID         int
		UserID     int
		Score      int
		Total      int
		CreatedAt  string
		Percentage float64 // tambahan: total dibagi score
	}

	var histories []History

	for rows.Next() {
		var h History
		var createdAt string

		if err := rows.Scan(&h.ID, &h.UserID, &h.Score, &h.Total, &createdAt); err != nil {
			log.Println("Scan error:", err)
			continue
		}

		// Parse tanggal
		t, err := time.Parse("2006-01-02 15:04:05", createdAt)
		if err != nil {
			h.CreatedAt = createdAt
		} else {
			h.CreatedAt = t.Format("02-01-2006 15:04") // dd-mm-yyyy HH:mm
		}

		// Hitung persentase Score/Total
		if h.Total > 0 {
			h.Percentage = (float64(h.Score) / float64(h.Total)) * 100
		} else {
			h.Percentage = 0
		}

		histories = append(histories, h)
	}

	// Execute template
	if err := tmpl.ExecuteTemplate(w, "history.html", histories); err != nil {
		log.Println("Template execute error:", err)
	}
}
