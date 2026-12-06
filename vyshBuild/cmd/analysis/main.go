package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var storeClient = &http.Client{Timeout: 5 * time.Second}
var storeBaseURL = envOrDefault("STORE_URL", "http://127.0.0.1:8081")

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /analyses/{id}", analyze)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports", listReports)

	log.Println("Analysis запущен на http://127.0.0.1:8082")
	log.Fatal(http.ListenAndServe(":8082", mux))
}

func analyze(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var submission struct {
		Student      string     `json:"student"`
		AssignmentID string     `json:"assignment_id"`
		SubmittedAt  *time.Time `json:"submitted_at,omitempty"`
	}

	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&submission); err != nil {
			http.Error(w, "Invalid submission JSON", http.StatusBadRequest)
			return
		}

		submission.Student = strings.TrimSpace(submission.Student)
		submission.AssignmentID = strings.TrimSpace(submission.AssignmentID)

		if submission.Student == "" || submission.AssignmentID == "" {
			http.Error(w, "student and assignment_id are required", http.StatusBadRequest)
			return
		}
	}

	storeURL := storeBaseURL + "/artifacts/" + url.PathEscape(id)

	response, err := storeClient.Get(storeURL)
	if err != nil {
		http.Error(w, "Store is unavailable", http.StatusServiceUnavailable)
		return
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		// файл найден, можно читать его содержимое.
	case http.StatusBadRequest, http.StatusNotFound:
		http.Error(w, "Invalid or unknown artifact ID", response.StatusCode)
		return
	default:
		http.Error(w, "Store could not return the file", http.StatusBadGateway)
		return
	}

	size, err := io.Copy(io.Discard, response.Body)
	if err != nil {
		http.Error(w, "Could not read the file from Store", http.StatusBadGateway)
		return
	}

	result := struct {
		ArtifactID   string     `json:"artifact_id"`
		SizeBytes    int64      `json:"size_bytes"`
		Passed       bool       `json:"passed"`
		Student      string     `json:"student,omitempty"`
		AssignmentID string     `json:"assignment_id,omitempty"`
		AnalyzedAt   time.Time  `json:"analyzed_at"`
		SubmittedAt  *time.Time `json:"submitted_at,omitempty"`
	}{
		ArtifactID:   id,
		SizeBytes:    size,
		Passed:       size > 0,
		Student:      submission.Student,
		AssignmentID: submission.AssignmentID,
		AnalyzedAt:   time.Now().UTC(),
		SubmittedAt:  submission.SubmittedAt,
	}

	reportJSON, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		http.Error(w, "Could not encode the report", http.StatusInternalServerError)
		return
	}

	if err := os.MkdirAll("reports", 0755); err != nil {
		http.Error(w, "Could not create the reports directory", http.StatusInternalServerError)
		return
	}

	reportPath := filepath.Join("reports", id+".json")
	if err := writeReport(reportPath, reportJSON); err != nil {
		http.Error(w, "Could not save the report", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func writeReport(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".report-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}

	return os.Rename(file.Name(), path)
}

func listReports(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")

	files, err := filepath.Glob(filepath.Join("reports", "artifact-*.json"))
	if err != nil {
		http.Error(w, "Could not list reports", http.StatusInternalServerError)
		return
	}

	reports := make([]json.RawMessage, 0)
	passed := 0

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			http.Error(w, "Could not read report", http.StatusInternalServerError)
			return
		}

		var report struct {
			AssignmentID string `json:"assignment_id"`
			Passed       bool   `json:"passed"`
		}
		if err := json.Unmarshal(data, &report); err != nil {
			http.Error(w, "Could not decode report", http.StatusInternalServerError)
			return
		}

		if report.AssignmentID != assignmentID {
			continue
		}

		reports = append(reports, json.RawMessage(data))
		if report.Passed {
			passed++
		}
	}

	summary := struct {
		AssignmentID string            `json:"assignment_id"`
		Total        int               `json:"total"`
		Passed       int               `json:"passed"`
		Failed       int               `json:"failed"`
		Reports      []json.RawMessage `json:"reports"`
	}{
		AssignmentID: assignmentID,
		Total:        len(reports),
		Passed:       passed,
		Failed:       len(reports) - passed,
		Reports:      reports,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(summary)
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
