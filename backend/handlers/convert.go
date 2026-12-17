package handlers

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"g711-audio-conv/converter"
)

const defaultMaxUploadBytes = 50 * 1024 * 1024 // 50MB

// ConversionsDir is the base directory for storing conversion jobs.
// Each job gets a unique subdirectory with input/ and output/ folders.
var ConversionsDir = getConversionsDir()

func getConversionsDir() string {
	dir := os.Getenv("CONVERSIONS_DIR")
	if dir == "" {
		dir = "./conversions"
	}
	return dir
}

// generateJobID creates a short unique identifier for a conversion job.
func generateJobID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("%x", b)
}

// createJobDir creates a structured job directory: conversions/<jobID>/{input,output}
func createJobDir(jobID string) (jobDir, inputDir, outputDir string, err error) {
	jobDir = filepath.Join(ConversionsDir, jobID)
	inputDir = filepath.Join(jobDir, "input")
	outputDir = filepath.Join(jobDir, "output")

	if err = os.MkdirAll(inputDir, 0755); err != nil {
		return
	}
	err = os.MkdirAll(outputDir, 0755)
	return
}

// requestOptions is everything parsed from the multipart form.
type requestOptions struct {
	converter.ConvertOptions
	// preset is the "preset" form field: "" (auto-detect from filename),
	// a prefix key such as "moh_", or "custom" (use target_db as sent).
	preset      string
	hasTargetDB bool
}

// resolveTarget decides the normalization target for one file and reports
// which preset it came from.
//
//   - preset=<prefix>  → that preset's target (per-file override in the UI)
//   - preset=custom    → target_db as sent
//   - preset absent    → filename prefix wins, else target_db, else -6 dB
func (o requestOptions) resolveTarget(filename string) (float64, converter.FileType) {
	if ft, ok := converter.LookupPrefix(o.preset); ok {
		return ft.TargetDB, ft
	}
	detected := converter.DetectPrefix(filename)
	if o.preset != "custom" && detected.Prefix != "" {
		return detected.TargetDB, detected
	}
	if o.hasTargetDB {
		return o.TargetDB, detected
	}
	return converter.DefaultFileType.TargetDB, detected
}

// outputName strips a known prefix and appends a timestamp: aa_menu.mp3 → menu_c-20260101-120000.wav
func outputName(filename string, ft converter.FileType, ext string) string {
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	if ft.Prefix != "" && strings.HasPrefix(strings.ToLower(base), ft.Prefix) {
		base = base[len(ft.Prefix):]
	}
	return base + "_c-" + time.Now().Format("20060102-150405") + ext
}

// ConvertHandler handles POST /api/convert for single file conversion.
func ConvertHandler(maxUploadMB int64) http.HandlerFunc {
	maxBytes := maxUploadMB * 1024 * 1024
	if maxBytes <= 0 {
		maxBytes = defaultMaxUploadBytes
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
			http.Error(w, "No file was uploaded", http.StatusBadRequest)
			return
		}
		defer file.Close()

		opts := parseConvertOptions(r)
		var fileType converter.FileType
		opts.TargetDB, fileType = opts.resolveTarget(header.Filename)

		jobID := generateJobID()
		jobDir, inputDir, outputDir, err := createJobDir(jobID)
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer os.RemoveAll(jobDir)

		log.Printf("Job %s: converting %s (type=%s, format=%s, target=%.1f)", jobID, header.Filename, fileType.Label, opts.Format, opts.TargetDB)

		inputPath := filepath.Join(inputDir, filepath.Base(header.Filename))
		if err := saveUpload(file, inputPath); err != nil {
			http.Error(w, "Failed to save uploaded file", http.StatusInternalServerError)
			return
		}

		format := converter.Formats[opts.Format]
		outName := outputName(header.Filename, fileType, format.Extension)
		outputPath := filepath.Join(outputDir, outName)
		opts.InputPath, opts.OutputPath = inputPath, outputPath

		result := converter.Convert(r.Context(), opts.ConvertOptions)
		if !result.Success {
			log.Printf("Job %s: FAILED — %s", jobID, result.Error)
			http.Error(w, friendlyError(result.Error), http.StatusUnprocessableEntity)
			return
		}

		outputStats, outErr := converter.AnalyzeAudio(r.Context(), outputPath)
		if result.InputErr == nil {
			log.Printf("Job %s: INPUT  — %s", jobID, result.InputStats.FormatStats())
		}
		if outErr == nil {
			log.Printf("Job %s: OUTPUT — %s", jobID, outputStats.FormatStats())
		}

		h := w.Header()
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": outName}))
		h.Set("Content-Type", "audio/wav")
		h.Set("X-Job-ID", jobID)
		h.Set("X-File-Type", fileType.Label)
		h.Set("X-Preset", fileType.Prefix)
		if opts.Normalize {
			h.Set("X-Normalization-DB", fmt.Sprintf("%.1f", opts.TargetDB))
		}
		if result.InputErr == nil {
			h.Set("X-Input-Loudness", fmt.Sprintf("%.1f", result.InputStats.InputLoudness))
			h.Set("X-Input-Peak", fmt.Sprintf("%.1f", result.InputStats.InputTruePeak))
			h.Set("X-Input-LRA", fmt.Sprintf("%.1f", result.InputStats.InputLRA))
		}
		if outErr == nil {
			h.Set("X-Output-Loudness", fmt.Sprintf("%.1f", outputStats.InputLoudness))
			h.Set("X-Output-Peak", fmt.Sprintf("%.1f", outputStats.InputTruePeak))
			h.Set("X-Output-LRA", fmt.Sprintf("%.1f", outputStats.InputLRA))
		}

		log.Printf("Job %s: SUCCESS — %s", jobID, outName)
		http.ServeFile(w, r, outputPath)
	}
}

func saveUpload(src io.Reader, path string) error {
	dst, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

func uploadError(err error, maxUploadMB int64) string {
	if strings.Contains(err.Error(), "too large") {
		return fmt.Sprintf("File is larger than the %d MB limit", maxUploadMB)
	}
	return "Upload was incomplete or malformed — please try again"
}

// friendlyError turns ffmpeg noise into a short, actionable message.
func friendlyError(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "silent"):
		return "This file is silent, so there is nothing to normalize. Turn off normalization or check the source."
	case strings.Contains(lower, "invalid data found"), strings.Contains(lower, "does not contain any stream"),
		strings.Contains(lower, "matches no streams"):
		return "This doesn't look like a readable audio file. Check the file isn't corrupt or a renamed video/document."
	case strings.Contains(lower, "timed out"):
		return "Conversion took too long and was stopped. Try a shorter file."
	case strings.Contains(lower, "context canceled"):
		return "Conversion was cancelled."
	}
	return "Conversion failed: " + raw
}

// FormatsHandler returns available output formats as JSON.
func FormatsHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, converter.GetFormatList())
}

// PrefixesHandler returns known file prefixes and their normalization targets.
func PrefixesHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, converter.GetAllPrefixes())
}

// ConfigHandler returns limits and option lists the UI needs in one request.
func ConfigHandler(maxUploadMB int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"maxUploadMB": maxUploadMB,
			"formats":     converter.GetFormatList(),
			"prefixes":    converter.GetAllPrefixes(),
		})
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// parseConvertOptions extracts conversion options from form values.
func parseConvertOptions(r *http.Request) requestOptions {
	opts := requestOptions{
		ConvertOptions: converter.ConvertOptions{
			Format:    r.FormValue("format"),
			Normalize: r.FormValue("normalize") != "false",
			Bandpass:  r.FormValue("bandpass") == "true",
		},
		preset: r.FormValue("preset"),
	}

	if _, ok := converter.Formats[opts.Format]; !ok {
		opts.Format = "wav-pcm"
	}

	if t, err := strconv.ParseFloat(r.FormValue("target_db"), 64); err == nil && t < 0 && t >= -60 {
		opts.TargetDB = t
		opts.hasTargetDB = true
	}
	if low, err := strconv.ParseFloat(r.FormValue("bandpass_low"), 64); err == nil {
		opts.BandpassLow = low
	}
	if high, err := strconv.ParseFloat(r.FormValue("bandpass_high"), 64); err == nil {
		opts.BandpassHigh = high
	}
	if opts.BandpassLow >= opts.BandpassHigh && opts.BandpassHigh > 0 {
		opts.BandpassLow, opts.BandpassHigh = 0, 0 // fall back to telephony defaults
	}
	return opts
}
