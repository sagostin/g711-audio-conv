package converter

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// AudioStats holds loudness analysis results from ffmpeg's loudnorm filter.
type AudioStats struct {
	InputLoudness  float64 `json:"input_loudness"`  // Integrated loudness (LUFS)
	InputTruePeak  float64 `json:"input_true_peak"` // True peak (dBTP)
	InputLRA       float64 `json:"input_lra"`       // Loudness Range
	InputThreshold float64 `json:"input_threshold"` // Loudness threshold
}

// loudnormOutput maps the JSON keys from ffmpeg's loudnorm print_format=json output.
type loudnormOutput struct {
	InputI      string `json:"input_i"`
	InputTP     string `json:"input_tp"`
	InputLRA    string `json:"input_lra"`
	InputThresh string `json:"input_thresh"`
}

// jsonBlockRe matches the JSON object that loudnorm prints to stderr.
var jsonBlockRe = regexp.MustCompile(`(?s)\{[^{}]*"input_i"[^{}]*\}`)

// AnalyzeAudio measures loudness statistics for the file as-is.
func AnalyzeAudio(ctx context.Context, filePath string) (AudioStats, error) {
	return analyzeWithFilters(ctx, filePath, nil)
}

// analyzeWithFilters measures loudness after applying the given filter chain.
// Used to measure the signal exactly as it will be before gain is applied
// (downmixed, resampled and band-limited), so the computed gain lands on target.
func analyzeWithFilters(ctx context.Context, filePath string, pre []string) (AudioStats, error) {
	chain := append(append([]string{}, pre...), "loudnorm=print_format=json")
	output, err := runFFmpeg(ctx,
		"-i", filePath,
		"-map", "0:a:0",
		"-af", strings.Join(chain, ","),
		"-f", "null", "-",
	)
	if err != nil {
		return AudioStats{}, fmt.Errorf("ffmpeg analyze failed: %v (output: %s)", err, tail(output))
	}
	return parseLoudnormJSON(string(output))
}

// parseLoudnormJSON extracts the loudnorm JSON block from ffmpeg output.
func parseLoudnormJSON(output string) (AudioStats, error) {
	match := jsonBlockRe.FindString(output)
	if match == "" {
		return AudioStats{}, fmt.Errorf("no loudnorm JSON found in ffmpeg output")
	}

	var ln loudnormOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(match)), &ln); err != nil {
		return AudioStats{}, fmt.Errorf("failed to parse loudnorm JSON: %v", err)
	}

	stats := AudioStats{
		InputLoudness:  parseFloat(ln.InputI),
		InputTruePeak:  parseFloat(ln.InputTP),
		InputLRA:       parseFloat(ln.InputLRA),
		InputThreshold: parseFloat(ln.InputThresh),
	}
	// Digital silence reports -inf; a gain computed from it would be meaningless.
	if stats.InputTruePeak < -90 {
		return stats, fmt.Errorf("input is silent (peak %.1f dB)", stats.InputTruePeak)
	}
	return stats, nil
}

// BuildNormalizationFilters constructs the filter chain for peak normalization:
//
//  1. volume — a single linear gain so the true peak lands at targetDB.
//     Quiet parts stay proportionally quiet; dynamics are untouched.
//  2. compand — hard ceiling at targetDB as a safety net.
func BuildNormalizationFilters(stats AudioStats, targetDB float64) []string {
	gainDB := targetDB - stats.InputTruePeak
	return []string{
		fmt.Sprintf("volume=%.2fdB", gainDB),
		fmt.Sprintf("compand=attacks=0:decays=0:points=-80/-80|%.1f/%.1f|0/%.1f",
			targetDB, targetDB, targetDB),
	}
}

// parseFloat converts a string to float64, returning 0 on error.
func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

// FormatStats returns a human-readable summary of the audio stats.
func (s AudioStats) FormatStats() string {
	return fmt.Sprintf("loudness: %.1f LUFS, peak: %.1f dBTP, LRA: %.1f",
		s.InputLoudness, s.InputTruePeak, s.InputLRA)
}

// tail returns the last part of ffmpeg output, which is where the error is.
func tail(b []byte) string {
	const n = 600
	s := strings.TrimSpace(string(b))
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
