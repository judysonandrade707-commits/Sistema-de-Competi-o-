package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed templates/*.html static/*
var embeddedAssets embed.FS

const maxUploadSize = 5 << 20

type GuestGroup string

type RSVPStatus string

const (
	Family  GuestGroup = "Família"
	Friends GuestGroup = "Amigos"

	Pending   RSVPStatus = "Pendente"
	Confirmed RSVPStatus = "Confirmado"
	Declined  RSVPStatus = "Não vai"
)

var guestGroups = []GuestGroup{Family, Friends}

type Party struct {
	Celebrant string `json:"celebrant"`
	Date      string `json:"date"`
	Time      string `json:"time"`
	Location  string `json:"location"`
	Theme     string `json:"theme"`
	Message   string `json:"message"`
}

type Guest struct {
	ID        int        `json:"id"`
	Name      string     `json:"name"`
	Group     GuestGroup `json:"group"`
	Photo     string     `json:"photo,omitempty"`
	RSVP      RSVPStatus `json:"rsvp"`
	Notes     string     `json:"notes,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type Task struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	Category  string    `json:"category"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
}

type Store struct {
	Version     int     `json:"version"`
	NextGuestID int     `json:"next_guest_id"`
	NextTaskID  int     `json:"next_task_id"`
	Party       Party   `json:"party"`
	Guests      []Guest `json:"guests"`
	Tasks       []Task  `json:"tasks"`
}

type App struct {
	mu         sync.RWMutex
	store      Store
	templates  *template.Template
	storePath  string
	uploadsDir string
	logger     *slog.Logger
}

type GroupView struct {
	Name   GuestGroup
	Slug   string
	Icon   string
	Guests []Guest
}

type DashboardStats struct {
	Guests    int
	Confirmed int
	Pending   int
	Declined  int
	Tasks     int
	TasksDone int
	Progress  int
}

type HomePage struct {
	Title       string
	Message     string
	MessageType string
	Party       Party
	Groups      []GroupView
	Tasks       []Task
	Stats       DashboardStats
	EventISO    string
	EventLabel  string
}

type pendingGuest struct {
	Name      string
	Group     GuestGroup
	PhotoPath string
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	app, err := newApp(logger)
	if err != nil {
		logger.Error("não foi possível iniciar a aplicação", "erro", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	staticFS, err := fs.Sub(embeddedAssets, "static")
	if err != nil {
		logger.Error("não foi possível carregar arquivos estáticos", "erro", err)
		os.Exit(1)
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	mux.Handle("GET /uploads/", http.StripPrefix("/uploads/", http.FileServer(http.Dir(app.uploadsDir))))
	mux.HandleFunc("GET /", app.home)
	mux.HandleFunc("GET /health", app.health)
	mux.HandleFunc("POST /party/update", app.updateParty)
	mux.HandleFunc("POST /guests/batch", app.addGuestsBatch)
	mux.HandleFunc("POST /guests/update", app.updateGuest)
	mux.HandleFunc("POST /guests/rsvp", app.updateRSVP)
	mux.HandleFunc("POST /guests/delete", app.deleteGuest)
	mux.HandleFunc("POST /tasks/add", app.addTask)
	mux.HandleFunc("POST /tasks/toggle", app.toggleTask)
	mux.HandleFunc("POST /tasks/delete", app.deleteTask)

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           app.securityHeaders(app.requestLog(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	logger.Info("Celebra iniciado", "url", "http://localhost:"+port)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("servidor encerrado", "erro", err)
		os.Exit(1)
	}
}

func newApp(logger *slog.Logger) (*App, error) {
	funcs := template.FuncMap{
		"add":        func(a, b int) int { return a + b },
		"initials":   initials,
		"seq":        sequence,
		"statusSlug": statusSlug,
	}
	templates, err := template.New("base").Funcs(funcs).ParseFS(embeddedAssets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("carregar templates: %w", err)
	}

	dataDir := strings.TrimSpace(os.Getenv("CELEBRA_DATA_DIR"))
	if dataDir == "" {
		dataDir = "data"
	}
	uploadsDir := filepath.Join(dataDir, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		return nil, fmt.Errorf("criar diretório de dados: %w", err)
	}
	app := &App{
		templates: templates, storePath: filepath.Join(dataDir, "store.json"),
		uploadsDir: uploadsDir, logger: logger,
	}
	if err := app.load(); err != nil {
		return nil, err
	}
	return app, nil
}

func defaultStore() Store {
	return Store{
		Version: 1, NextGuestID: 1, NextTaskID: 4,
		Party: Party{Celebrant: "Meu aniversário", Theme: "Celebração especial"},
		Tasks: []Task{
			{ID: 1, Title: "Definir o local da festa", Category: "Organização", CreatedAt: time.Now()},
			{ID: 2, Title: "Escolher bolo e doces", Category: "Comidas", CreatedAt: time.Now()},
			{ID: 3, Title: "Enviar os convites", Category: "Convidados", CreatedAt: time.Now()},
		},
	}
}

func (a *App) load() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store = defaultStore()
	body, err := os.ReadFile(a.storePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return a.saveLocked()
		}
		return fmt.Errorf("ler dados: %w", err)
	}
	var stored Store
	if err := json.Unmarshal(body, &stored); err != nil {
		return fmt.Errorf("decodificar %s: %w", a.storePath, err)
	}
	// Arquivos de versões anteriores não são reaproveitados para evitar misturar conceitos.
	if stored.Version != 1 {
		return a.saveLocked()
	}
	a.store = stored
	a.normalizeLocked()
	return nil
}

func (a *App) normalizeLocked() {
	if a.store.NextGuestID < 1 {
		a.store.NextGuestID = 1
	}
	if a.store.NextTaskID < 1 {
		a.store.NextTaskID = 1
	}
	for i := range a.store.Guests {
		if !validGroup(a.store.Guests[i].Group) {
			a.store.Guests[i].Group = Friends
		}
		if !validRSVP(a.store.Guests[i].RSVP) {
			a.store.Guests[i].RSVP = Pending
		}
		if a.store.Guests[i].ID >= a.store.NextGuestID {
			a.store.NextGuestID = a.store.Guests[i].ID + 1
		}
	}
	for i := range a.store.Tasks {
		if a.store.Tasks[i].ID >= a.store.NextTaskID {
			a.store.NextTaskID = a.store.Tasks[i].ID + 1
		}
	}
}

func (a *App) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(a.storePath), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(a.store, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(a.storePath), "store-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, a.storePath)
}

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	a.mu.RLock()
	party := a.store.Party
	guests := append([]Guest(nil), a.store.Guests...)
	tasks := append([]Task(nil), a.store.Tasks...)
	a.mu.RUnlock()

	sort.SliceStable(guests, func(i, j int) bool {
		if guests[i].RSVP != guests[j].RSVP {
			return rsvpOrder(guests[i].RSVP) < rsvpOrder(guests[j].RSVP)
		}
		return strings.ToLower(guests[i].Name) < strings.ToLower(guests[j].Name)
	})
	sort.SliceStable(tasks, func(i, j int) bool {
		if tasks[i].Done != tasks[j].Done {
			return !tasks[i].Done
		}
		return tasks[i].CreatedAt.Before(tasks[j].CreatedAt)
	})

	stats := calculateStats(guests, tasks)
	views := make([]GroupView, 0, len(guestGroups))
	for _, group := range guestGroups {
		view := GroupView{Name: group, Slug: groupSlug(group), Icon: groupIcon(group)}
		for _, guest := range guests {
			if guest.Group == group {
				view.Guests = append(view.Guests, guest)
			}
		}
		views = append(views, view)
	}

	message, messageType := flashMessage(r.URL.Query())
	page := HomePage{
		Title: "Celebra — Planejador de Aniversário", Party: party, Groups: views,
		Tasks: tasks, Stats: stats, Message: message, MessageType: messageType,
		EventISO: eventISO(party), EventLabel: eventLabel(party),
	}
	if err := a.templates.ExecuteTemplate(w, "index.html", page); err != nil {
		a.logger.Error("renderizar página", "erro", err)
		http.Error(w, "Não foi possível abrir o painel.", http.StatusInternalServerError)
	}
}

func (a *App) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"status":"ok","service":"celebra"}`)
}

func (a *App) updateParty(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "evento", "Não foi possível ler o formulário.", true)
		return
	}
	party := Party{
		Celebrant: cleanText(r.FormValue("celebrant"), 80),
		Date: cleanText(r.FormValue("date"), 10),
		Time: cleanText(r.FormValue("time"), 5),
		Location: cleanText(r.FormValue("location"), 140),
		Theme: cleanText(r.FormValue("theme"), 80),
		Message: cleanText(r.FormValue("message"), 300),
	}
	if party.Celebrant == "" {
		redirect(w, r, "evento", "Informe o nome do aniversariante ou do evento.", true)
		return
	}
	if party.Date != "" {
		if _, err := time.Parse("2006-01-02", party.Date); err != nil {
			redirect(w, r, "evento", "A data informada não é válida.", true)
			return
		}
	}
	if party.Time != "" {
		if _, err := time.Parse("15:04", party.Time); err != nil {
			redirect(w, r, "evento", "O horário informado não é válido.", true)
			return
		}
	}
	a.mu.Lock()
	a.store.Party = party
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		a.logger.Error("salvar evento", "erro", err)
		redirect(w, r, "evento", "Não foi possível salvar o evento.", true)
		return
	}
	redirect(w, r, "evento", "Informações do aniversário atualizadas.", false)
}

func (a *App) addGuestsBatch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 60<<20)
	if err := r.ParseMultipartForm(60 << 20); err != nil {
		redirect(w, r, "convidados", "O formulário é muito grande ou inválido.", true)
		return
	}
	var pending []pendingGuest
	for _, group := range guestGroups {
		prefix := groupSlug(group)
		for index := 0; index < 5; index++ {
			name := cleanText(r.FormValue(fmt.Sprintf("%s_name_%d", prefix, index)), 80)
			if name == "" {
				continue
			}
			photo, err := a.saveOptionalUpload(r.MultipartForm, fmt.Sprintf("%s_photo_%d", prefix, index))
			if err != nil {
				cleanupPhotos(pending, a.uploadsDir)
				redirect(w, r, "convidados", err.Error(), true)
				return
			}
			pending = append(pending, pendingGuest{Name: name, Group: group, PhotoPath: photo})
		}
	}
	if len(pending) == 0 {
		redirect(w, r, "convidados", "Preencha pelo menos um nome.", true)
		return
	}

	a.mu.Lock()
	for _, item := range pending {
		a.store.Guests = append(a.store.Guests, Guest{
			ID: a.store.NextGuestID, Name: item.Name, Group: item.Group,
			Photo: item.PhotoPath, RSVP: Pending, CreatedAt: time.Now(),
		})
		a.store.NextGuestID++
	}
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		cleanupPhotos(pending, a.uploadsDir)
		a.logger.Error("salvar convidados", "erro", err)
		redirect(w, r, "convidados", "Não foi possível salvar os convidados.", true)
		return
	}
	redirect(w, r, "convidados", fmt.Sprintf("%d convidado(s) adicionado(s).", len(pending)), false)
}

func (a *App) updateGuest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 7<<20)
	if err := r.ParseMultipartForm(7 << 20); err != nil {
		redirect(w, r, "convidados", "O formulário é muito grande ou inválido.", true)
		return
	}
	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		redirect(w, r, "convidados", "Convidado inválido.", true)
		return
	}
	name := cleanText(r.FormValue("name"), 80)
	group := GuestGroup(r.FormValue("group"))
	status := RSVPStatus(r.FormValue("rsvp"))
	notes := cleanText(r.FormValue("notes"), 180)
	if name == "" || !validGroup(group) || !validRSVP(status) {
		redirect(w, r, "convidados", "Revise nome, grupo e confirmação.", true)
		return
	}
	newPhoto, err := a.saveOptionalUpload(r.MultipartForm, "photo")
	if err != nil {
		redirect(w, r, "convidados", err.Error(), true)
		return
	}

	a.mu.Lock()
	index := guestIndex(a.store.Guests, id)
	if index < 0 {
		a.mu.Unlock()
		removePhoto(newPhoto, a.uploadsDir)
		redirect(w, r, "convidados", "Convidado não encontrado.", true)
		return
	}
	oldPhoto := a.store.Guests[index].Photo
	a.store.Guests[index].Name = name
	a.store.Guests[index].Group = group
	a.store.Guests[index].RSVP = status
	a.store.Guests[index].Notes = notes
	if newPhoto != "" {
		a.store.Guests[index].Photo = newPhoto
	}
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		removePhoto(newPhoto, a.uploadsDir)
		redirect(w, r, "convidados", "Não foi possível salvar as alterações.", true)
		return
	}
	if newPhoto != "" {
		removePhoto(oldPhoto, a.uploadsDir)
	}
	redirect(w, r, "convidados", "Convidado atualizado.", false)
}

func (a *App) updateRSVP(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "convidados", "Não foi possível ler a confirmação.", true)
		return
	}
	id, err := strconv.Atoi(r.FormValue("id"))
	status := RSVPStatus(r.FormValue("rsvp"))
	if err != nil || !validRSVP(status) {
		redirect(w, r, "convidados", "Confirmação inválida.", true)
		return
	}
	a.mu.Lock()
	index := guestIndex(a.store.Guests, id)
	if index < 0 {
		a.mu.Unlock()
		redirect(w, r, "convidados", "Convidado não encontrado.", true)
		return
	}
	a.store.Guests[index].RSVP = status
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		redirect(w, r, "convidados", "Não foi possível atualizar a confirmação.", true)
		return
	}
	redirect(w, r, "convidados", "Confirmação atualizada.", false)
}

func (a *App) deleteGuest(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "convidados", "Solicitação inválida.", true)
		return
	}
	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		redirect(w, r, "convidados", "Convidado inválido.", true)
		return
	}
	a.mu.Lock()
	index := guestIndex(a.store.Guests, id)
	if index < 0 {
		a.mu.Unlock()
		redirect(w, r, "convidados", "Convidado não encontrado.", true)
		return
	}
	photo := a.store.Guests[index].Photo
	a.store.Guests = append(a.store.Guests[:index], a.store.Guests[index+1:]...)
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		redirect(w, r, "convidados", "Não foi possível excluir o convidado.", true)
		return
	}
	removePhoto(photo, a.uploadsDir)
	redirect(w, r, "convidados", "Convidado excluído.", false)
}

func (a *App) addTask(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "checklist", "Não foi possível ler a tarefa.", true)
		return
	}
	title := cleanText(r.FormValue("title"), 120)
	category := cleanText(r.FormValue("category"), 40)
	if title == "" {
		redirect(w, r, "checklist", "Informe o que precisa ser feito.", true)
		return
	}
	if category == "" {
		category = "Geral"
	}
	a.mu.Lock()
	a.store.Tasks = append(a.store.Tasks, Task{ID: a.store.NextTaskID, Title: title, Category: category, CreatedAt: time.Now()})
	a.store.NextTaskID++
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		redirect(w, r, "checklist", "Não foi possível adicionar a tarefa.", true)
		return
	}
	redirect(w, r, "checklist", "Tarefa adicionada ao checklist.", false)
}

func (a *App) toggleTask(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "checklist", "Solicitação inválida.", true)
		return
	}
	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		redirect(w, r, "checklist", "Tarefa inválida.", true)
		return
	}
	a.mu.Lock()
	index := taskIndex(a.store.Tasks, id)
	if index < 0 {
		a.mu.Unlock()
		redirect(w, r, "checklist", "Tarefa não encontrada.", true)
		return
	}
	a.store.Tasks[index].Done = !a.store.Tasks[index].Done
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		redirect(w, r, "checklist", "Não foi possível atualizar a tarefa.", true)
		return
	}
	redirect(w, r, "checklist", "Checklist atualizado.", false)
}

func (a *App) deleteTask(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirect(w, r, "checklist", "Solicitação inválida.", true)
		return
	}
	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		redirect(w, r, "checklist", "Tarefa inválida.", true)
		return
	}
	a.mu.Lock()
	index := taskIndex(a.store.Tasks, id)
	if index < 0 {
		a.mu.Unlock()
		redirect(w, r, "checklist", "Tarefa não encontrada.", true)
		return
	}
	a.store.Tasks = append(a.store.Tasks[:index], a.store.Tasks[index+1:]...)
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		redirect(w, r, "checklist", "Não foi possível excluir a tarefa.", true)
		return
	}
	redirect(w, r, "checklist", "Tarefa excluída.", false)
}

func (a *App) saveOptionalUpload(form *multipart.Form, field string) (string, error) {
	files := form.File[field]
	if len(files) == 0 || files[0].Size == 0 {
		return "", nil
	}
	header := files[0]
	if header.Size > maxUploadSize {
		return "", fmt.Errorf("a imagem de %s ultrapassa 5 MB", field)
	}
	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("abrir imagem: %w", err)
	}
	defer file.Close()
	buffer := make([]byte, 512)
	n, err := io.ReadFull(file, buffer)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("ler imagem: %w", err)
	}
	mimeType := http.DetectContentType(buffer[:n])
	extensions := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}
	extension, ok := extensions[mimeType]
	if !ok {
		return "", fmt.Errorf("use apenas imagens JPG, PNG ou WebP")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("preparar imagem: %w", err)
	}
	token := make([]byte, 12)
	if _, err := rand.Read(token); err != nil {
		return "", fmt.Errorf("gerar nome da imagem: %w", err)
	}
	name := hex.EncodeToString(token) + extension
	path := filepath.Join(a.uploadsDir, name)
	output, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("salvar imagem: %w", err)
	}
	defer output.Close()
	if _, err := io.Copy(output, io.LimitReader(file, maxUploadSize+1)); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("salvar imagem: %w", err)
	}
	return "/uploads/" + name, nil
}

func calculateStats(guests []Guest, tasks []Task) DashboardStats {
	stats := DashboardStats{Guests: len(guests), Tasks: len(tasks)}
	for _, guest := range guests {
		switch guest.RSVP {
		case Confirmed:
			stats.Confirmed++
		case Declined:
			stats.Declined++
		default:
			stats.Pending++
		}
	}
	for _, task := range tasks {
		if task.Done {
			stats.TasksDone++
		}
	}
	if stats.Tasks > 0 {
		stats.Progress = stats.TasksDone * 100 / stats.Tasks
	}
	return stats
}

func eventISO(p Party) string {
	if p.Date == "" {
		return ""
	}
	timePart := p.Time
	if timePart == "" {
		timePart = "00:00"
	}
	if _, err := time.Parse("2006-01-02T15:04", p.Date+"T"+timePart); err != nil {
		return ""
	}
	return p.Date + "T" + timePart
}

func eventLabel(p Party) string {
	if p.Date == "" {
		return "Data a definir"
	}
	date, err := time.Parse("2006-01-02", p.Date)
	if err != nil {
		return "Data a definir"
	}
	months := []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}
	label := fmt.Sprintf("%02d de %s de %d", date.Day(), months[int(date.Month())-1], date.Year())
	if p.Time != "" {
		label += " às " + p.Time
	}
	return label
}

func cleanText(value string, limit int) string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	runes := []rune(value)
	if len(runes) > limit {
		value = string(runes[:limit])
	}
	return value
}

func validGroup(group GuestGroup) bool { return group == Family || group == Friends }
func validRSVP(status RSVPStatus) bool { return status == Pending || status == Confirmed || status == Declined }

func groupSlug(group GuestGroup) string {
	if group == Family {
		return "familia"
	}
	return "amigos"
}

func groupIcon(group GuestGroup) string {
	if group == Family {
		return "FA"
	}
	return "AM"
}

func statusSlug(status RSVPStatus) string {
	switch status {
	case Confirmed:
		return "confirmado"
	case Declined:
		return "nao-vai"
	default:
		return "pendente"
	}
}

func rsvpOrder(status RSVPStatus) int {
	switch status {
	case Confirmed:
		return 0
	case Pending:
		return 1
	default:
		return 2
	}
}

func initials(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "CE"
	}
	first := []rune(parts[0])
	if len(parts) == 1 {
		if len(first) == 1 {
			return strings.ToUpper(string(first[0]))
		}
		return strings.ToUpper(string(first[:2]))
	}
	last := []rune(parts[len(parts)-1])
	return strings.ToUpper(string(first[0]) + string(last[0]))
}

func sequence(count int) []int {
	items := make([]int, count)
	for i := range items {
		items[i] = i
	}
	return items
}

func guestIndex(guests []Guest, id int) int {
	for i := range guests {
		if guests[i].ID == id {
			return i
		}
	}
	return -1
}

func taskIndex(tasks []Task, id int) int {
	for i := range tasks {
		if tasks[i].ID == id {
			return i
		}
	}
	return -1
}

func cleanupPhotos(items []pendingGuest, uploadsDir string) {
	for _, item := range items {
		removePhoto(item.PhotoPath, uploadsDir)
	}
}

func removePhoto(publicPath, uploadsDir string) {
	if publicPath == "" {
		return
	}
	name := filepath.Base(strings.TrimPrefix(publicPath, "/uploads/"))
	if name == "." || name == "" {
		return
	}
	_ = os.Remove(filepath.Join(uploadsDir, name))
}

func redirect(w http.ResponseWriter, r *http.Request, anchor, message string, isError bool) {
	values := url.Values{"message": []string{message}}
	if isError {
		values.Set("type", "error")
	}
	http.Redirect(w, r, "/?"+values.Encode()+"#"+anchor, http.StatusSeeOther)
}

func flashMessage(values url.Values) (string, string) {
	message := cleanText(values.Get("message"), 220)
	kind := "success"
	if values.Get("type") == "error" {
		kind = "error"
	}
	return message, kind
}

func (a *App) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func (a *App) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		a.logger.Info("requisição", "método", r.Method, "caminho", r.URL.Path, "duração", time.Since(started).Round(time.Millisecond))
	})
}
