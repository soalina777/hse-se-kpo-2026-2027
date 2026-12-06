package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 10 * time.Second}
var storeBaseURL = envOrDefault("STORE_URL", "http://127.0.0.1:8081")
var analysisBaseURL = envOrDefault("ANALYSIS_URL", "http://127.0.0.1:8082")

//go:embed reports.html
var reportsPage []byte

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /reports", showReportsPage)
	mux.HandleFunc("POST /submissions", submit)
	mux.HandleFunc("GET /assignments/{id}/reports", assignmentReports)

	log.Println("Gateway запущен на http://127.0.0.1:8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

func showReportsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(reportsPage)
}

func submit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, "Invalid form or request exceeds 10 MiB", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()

	student := strings.TrimSpace(r.FormValue("student"))
	assignmentID := strings.TrimSpace(r.FormValue("assignment_id"))
	if student == "" || assignmentID == "" {
		http.Error(w, "student and assignment_id are required", http.StatusBadRequest)
		return
	}

	if assignmentID == "." || assignmentID == ".." {
		http.Error(w, "assignment_id cannot be . or ..", http.StatusBadRequest)
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file is required", http.StatusBadRequest)
		return
	}
	defer file.Close()

	submittedAt := time.Now().UTC()

	stored, err := client.Post(
		storeBaseURL+"/artifacts", "application/octet-stream", file,
	)
	if err != nil {
		http.Error(w, "Store is unavailable", http.StatusServiceUnavailable)
		return
	}
	defer stored.Body.Close()

	if stored.StatusCode != http.StatusCreated {
		http.Error(w, "Store could not save the file", http.StatusBadGateway)
		return
	}
	idBytes, err := io.ReadAll(stored.Body)
	id := strings.TrimSpace(string(idBytes))
	if err != nil || id == "" {
		http.Error(w, "Store did not return an artifact ID", http.StatusBadGateway)
		return
	}

	var metadata bytes.Buffer
	err = json.NewEncoder(&metadata).Encode(map[string]string{
		"student":       student,
		"assignment_id": assignmentID,
		"submitted_at":  submittedAt.Format(time.RFC3339Nano),
	})
	if err != nil {
		http.Error(w, "Could not encode submission data", http.StatusInternalServerError)
		return
	}

	analysisURL := analysisBaseURL + "/analyses/" + url.PathEscape(id)
	report, err := client.Post(analysisURL, "application/json", &metadata)
	if err != nil {
		http.Error(w, "Analysis is unavailable", http.StatusServiceUnavailable)
		return
	}
	defer report.Body.Close()

	forwardResponse(w, report)
}

func assignmentReports(w http.ResponseWriter, r *http.Request) {
	id := url.PathEscape(r.PathValue("id"))
	response, err := client.Get(analysisBaseURL + "/assignments/" + id + "/reports")
	if err != nil {
		http.Error(w, "Analysis is unavailable", http.StatusServiceUnavailable)
		return
	}
	defer response.Body.Close()

	forwardResponse(w, response)
}

func forwardResponse(w http.ResponseWriter, response *http.Response) {
	w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
	w.WriteHeader(response.StatusCode)
	if _, err := io.Copy(w, response.Body); err != nil {
		log.Printf("could not forward response: %v", err)
	}
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
