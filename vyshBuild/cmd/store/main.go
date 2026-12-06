package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("POST /artifacts", saveArtifact)
	mux.HandleFunc("GET /artifacts/{id}", getArtifact)

	log.Println("Store запущен на http://127.0.0.1:8081")
	log.Fatal(http.ListenAndServe(":8081", mux))
}

func health(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, "store is running")
}

func saveArtifact(w http.ResponseWriter, r *http.Request) {
	if err := os.MkdirAll("artifacts", 0755); err != nil {
		http.Error(w, "cannot create storage directory", http.StatusInternalServerError)
		return
	}

	file, err := os.CreateTemp("artifacts", "artifact-")
	if err != nil {
		http.Error(w, "cannot create file", http.StatusInternalServerError)
		return
	}

	_, copyErr := io.Copy(file, r.Body)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(file.Name())
		http.Error(w, "cannot save file", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusCreated)
	fmt.Fprintln(w, filepath.Base(file.Name()))
}

var artifactIDPattern = regexp.MustCompile(`^artifact-[0-9]+$`)

func getArtifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !artifactIDPattern.MatchString(id) {
		http.Error(w, "invalid artifact ID", http.StatusBadRequest)
		return
	}

	file, err := os.Open(filepath.Join("artifacts", id))
	if os.IsNotExist(err) {
		http.Error(w, "artifact not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "cannot open artifact", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	if _, err := io.Copy(w, file); err != nil {
		log.Printf("cannot send artifact %s: %v", id, err)
	}
}
