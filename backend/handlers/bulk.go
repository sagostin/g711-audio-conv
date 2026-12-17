package handlers

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"g711-audio-conv/converter"
)

const defaultMaxBulkUploadBytes = 200 * 1024 * 1024 // 200MB

// Supported audio extensions for extraction from ZIP.
var audioExtensions = map[string]bool{
	".mp3":  true,
	".wav":  true,
	".ogg":  true,
	".flac": true,
	".m4a":  true,
	".wma":  true,
	".aac":  true,
	".gsm":  true,
	".raw":  true,
}

// BulkConvertHandler handles POST /api/convert/bulk for ZIP uploads.
func BulkConvertHandler(maxUploadMB int64) http.HandlerFunc {
	maxBytes := maxUploadMB * 1024 * 1024
	if maxBytes <= 0 {
		maxBytes = defaultMaxBulkUploadBytes
	}

	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

		if err := r.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, uploadError(err, maxUploadMB), http.StatusRequestEntityTooLarge)
			return
		}
		defer r.MultipartForm.RemoveAll()

		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, fmt.Sprintf("No file provided: %v", err), http.StatusBadRequest)
			return
		}
		defer file.Close()

		// Verify it's a ZIP file
		if !strings.HasSuffix(strings.ToLower(header.Filename), ".zip") {
			http.Error(w, "Only ZIP files are supported for bulk conversion", http.StatusBadRequest)
			return
		}

		opts := parseConvertOptions(r)

		// Create unique job directory
		jobID := generateJobID()
		jobDir, inputDir, outputDir, err := createJobDir(jobID)
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer os.RemoveAll(jobDir)

		log.Printf("Job %s: bulk conversion from %s", jobID, header.Filename)

		// Save uploaded ZIP
		zipPath := filepath.Join(jobDir, "upload.zip")
		dst, err := os.Create(zipPath)
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if _, err := io.Copy(dst, file); err != nil {
			dst.Close()
			http.Error(w, "Failed to save uploaded file", http.StatusInternalServerError)
			return
		}
		dst.Close()

		// Extract ZIP
		audioFiles, err := extractZip(zipPath, inputDir, maxBytes*4)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to extract ZIP: %v", err), http.StatusBadRequest)
			return
		}

		if len(audioFiles) == 0 {
			http.Error(w, "No audio files found in ZIP", http.StatusBadRequest)
			return
		}

		// Convert files in parallel; the converter's global slot pool bounds
		// how many ffmpeg processes actually run at once.
		format := converter.Formats[opts.Format]
		type fileResult struct {
			lines []string
			ok    bool
		}
		results := make([]fileResult, len(audioFiles))
		var wg sync.WaitGroup
		for i, audioFile := range audioFiles {
			wg.Add(1)
			go func(i int, audioFile string) {
				defer wg.Done()
				baseName := filepath.Base(audioFile)
				fileOpts := opts
				var fileType converter.FileType
				fileOpts.TargetDB, fileType = opts.resolveTarget(baseName)
				outName := outputName(baseName, fileType, format.Extension)
				fileOpts.InputPath = audioFile
				fileOpts.OutputPath = filepath.Join(outputDir, outName)

				result := converter.Convert(r.Context(), fileOpts.ConvertOptions)
				if !result.Success {
					results[i] = fileResult{lines: []string{
						fmt.Sprintf("[FAIL] %s", baseName),
						fmt.Sprintf("       Error: %s", friendlyError(result.Error)),
					}}
					return
				}
				lines := []string{
					fmt.Sprintf("[OK]  %s", baseName),
					fmt.Sprintf("      Type: %s | Target: %.1f dB | Output: %s", fileType.Description, fileOpts.TargetDB, outName),
				}
				if result.InputErr == nil {
					lines = append(lines, fmt.Sprintf("      INPUT  — %s", result.InputStats.FormatStats()))
				}
				if outStats, err := converter.AnalyzeAudio(r.Context(), fileOpts.OutputPath); err == nil {
					lines = append(lines, fmt.Sprintf("      OUTPUT — %s", outStats.FormatStats()))
				}
				results[i] = fileResult{lines: lines, ok: true}
			}(i, audioFile)
		}
		wg.Wait()

		var logEntries []string
		logEntries = append(logEntries, "=== Audio Converter — Conversion Log ===")
		logEntries = append(logEntries, fmt.Sprintf("Job ID: %s", jobID))
		logEntries = append(logEntries, fmt.Sprintf("Timestamp: %s", time.Now().Format(time.RFC3339)))
		logEntries = append(logEntries, fmt.Sprintf("Source: %s", header.Filename))
		logEntries = append(logEntries, fmt.Sprintf("Output Format: %s", format.Label))
		logEntries = append(logEntries, fmt.Sprintf("Normalization: %v", opts.Normalize))
		logEntries = append(logEntries, fmt.Sprintf("Bandpass: %v (%.0fHz - %.0fHz)", opts.Bandpass, opts.BandpassLow, opts.BandpassHigh))
		logEntries = append(logEntries, fmt.Sprintf("Total Files: %d", len(audioFiles)))
		logEntries = append(logEntries, "", "--- Per-File Results ---", "")

		successCount, failCount := 0, 0
		for _, fr := range results {
			if fr.ok {
				successCount++
			} else {
				failCount++
			}
			logEntries = append(logEntries, fr.lines...)
			logEntries = append(logEntries, "")
		}

		logEntries = append(logEntries, "--- Summary ---")
		logEntries = append(logEntries, fmt.Sprintf("Success: %d | Failed: %d | Total: %d", successCount, failCount, len(audioFiles)))

		// Write conversion log
		logPath := filepath.Join(outputDir, "conversion_log.txt")
		os.WriteFile(logPath, []byte(strings.Join(logEntries, "\n")), 0644)

		log.Printf("Job %s: bulk complete — %d success, %d failed", jobID, successCount, failCount)

		// Create output ZIP
		ts := time.Now().Format("20060102-150405")
		outputZipName := strings.TrimSuffix(header.Filename, ".zip") + "_c-" + ts + ".zip"
		outputZipPath := filepath.Join(jobDir, outputZipName)
		if err := createZip(outputDir, outputZipPath); err != nil {
			http.Error(w, fmt.Sprintf("Failed to create output ZIP: %v", err), http.StatusInternalServerError)
			return
		}

		// Send ZIP as download
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": outputZipName}))
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("X-Job-ID", jobID)

		outputZip, err := os.Open(outputZipPath)
		if err != nil {
			http.Error(w, "Failed to read output ZIP", http.StatusInternalServerError)
			return
		}
		defer outputZip.Close()

		stat, _ := outputZip.Stat()
		w.Header().Set("Content-Length", fmt.Sprintf("%d", stat.Size()))
		io.Copy(w, outputZip)
	}
}

// extractZip extracts audio files from a ZIP archive to the target directory,
// flattening folders. It stops if the uncompressed total exceeds maxTotal
// (guards against zip bombs).
func extractZip(zipPath, targetDir string, maxTotal int64) ([]string, error) {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	var audioFiles []string
	var total int64
	used := map[string]bool{}

	for _, f := range reader.File {
		base := filepath.Base(f.Name)
		if f.FileInfo().IsDir() || strings.HasPrefix(base, ".") || strings.Contains(f.Name, "__MACOSX") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(base))
		if !audioExtensions[ext] {
			continue
		}

		// Unique destination name when folders contain the same filename.
		name := base
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(base, filepath.Ext(base)), n, filepath.Ext(base))
		}
		used[strings.ToLower(name)] = true
		destPath := filepath.Join(targetDir, name)

		rc, err := f.Open()
		if err != nil {
			continue
		}
		outFile, err := os.Create(destPath)
		if err != nil {
			rc.Close()
			continue
		}
		n, err := io.Copy(outFile, io.LimitReader(rc, maxTotal-total+1))
		outFile.Close()
		rc.Close()
		total += n
		if total > maxTotal {
			return nil, fmt.Errorf("archive expands to more than %d MB", maxTotal/1024/1024)
		}
		if err != nil {
			continue
		}
		audioFiles = append(audioFiles, destPath)
	}

	return audioFiles, nil
}

// createZip creates a ZIP archive from all files in a directory.
func createZip(sourceDir, outputPath string) error {
	outFile, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	w := zip.NewWriter(outFile)
	defer w.Close()

	return filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}

		writer, err := w.Create(relPath)
		if err != nil {
			return err
		}

		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()

		_, err = io.Copy(writer, file)
		return err
	})
}
