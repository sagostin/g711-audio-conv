package converter

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// OutputFormat defines a supported audio output format.
type OutputFormat struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Extension  string   `json:"extension"`
	SampleRate int      `json:"sampleRate"`
	Channels   int      `json:"channels"`
	Codec      string   `json:"codec"`
	ExtraArgs  []string `json:"-"`
}

// formatList is the ordered list of supported output formats.
var formatList = []OutputFormat{
	{ID: "wav-pcm", Label: "Standard WAV (8kHz, 16-bit PCM)", Extension: ".wav", SampleRate: 8000, Channels: 1, Codec: "pcm_s16le"},
	{ID: "wav-ulaw", Label: "G.711 µ-law WAV (8kHz)", Extension: ".wav", SampleRate: 8000, Channels: 1, Codec: "pcm_mulaw"},
	{ID: "wav-alaw", Label: "G.711 A-law WAV (8kHz)", Extension: ".wav", SampleRate: 8000, Channels: 1, Codec: "pcm_alaw"},
	{ID: "g722", Label: "G.722 (16kHz)", Extension: ".wav", SampleRate: 16000, Channels: 1, Codec: "g722"},
}

// Formats indexes the supported formats by ID.
var Formats = func() map[string]OutputFormat {
	m := make(map[string]OutputFormat, len(formatList))
	for _, f := range formatList {
		m[f.ID] = f
	}
	return m
}()

// ConvertOptions holds all conversion parameters.
type ConvertOptions struct {
	InputPath    string
	OutputPath   string
	Format       string // format key from Formats map
	Normalize    bool
	TargetDB     float64 // normalization target (peak, dBFS)
	Bandpass     bool
	BandpassLow  float64 // highpass cutoff Hz
	BandpassHigh float64 // lowpass cutoff Hz
}

// ConvertResult holds the result of a conversion.
type ConvertResult struct {
	Success      bool
	OutputPath   string
	Format       string
	TargetDB     float64
	Bandpass     bool
	BandpassLow  float64
	BandpassHigh float64
	Error        string
	FFmpegCmd    string
	InputStats   AudioStats // the source file as uploaded
	InputErr     error
}

// Convert converts an audio file with the given options.
//
// The signal is first shaped into its final form (mono, target sample rate,
// optional bandpass). When normalizing, that shaped signal is measured and a
// single linear gain is applied so the output peak lands on the target.
// Measuring after shaping matters: downmixing, resampling to 8kHz and
// band-limiting all change the peak, so measuring the raw input misses the
// target by several dB.
//
// The output is muxed as a bare RIFF/WAVE (fmt + data chunks, no LIST/INFO
// metadata) in the same pass, for strict parsers such as Yealink phones.
func Convert(ctx context.Context, opts ConvertOptions) ConvertResult {
	result := ConvertResult{
		Format:       opts.Format,
		TargetDB:     opts.TargetDB,
		Bandpass:     opts.Bandpass,
		BandpassLow:  opts.BandpassLow,
		BandpassHigh: opts.BandpassHigh,
	}

	format, ok := Formats[opts.Format]
	if !ok {
		format = Formats["wav-pcm"]
		result.Format = format.ID
	}

	// Shape: downmix + resample, then band-limit. The sample format is pinned
	// so ffmpeg negotiates the same downmix in the measuring pass and the
	// encoding pass; left free, the two passes can differ by 3 dB on stereo
	// input and the ceiling then hard-clips the difference.
	filters := []string{
		fmt.Sprintf("aresample=%d", format.SampleRate),
		fmt.Sprintf("aformat=sample_fmts=dbl:channel_layouts=%s", channelLayout(format.Channels)),
	}
	if opts.Bandpass {
		low, high := opts.BandpassLow, opts.BandpassHigh
		if low <= 0 {
			low = 300
		}
		if high <= 0 {
			high = 3400
		}
		// The lowpass can't exceed Nyquist for the output rate.
		if nyq := float64(format.SampleRate) / 2; high >= nyq {
			high = nyq - 1
		}
		result.BandpassLow, result.BandpassHigh = low, high
		filters = append(filters,
			fmt.Sprintf("highpass=f=%.0f", low),
			fmt.Sprintf("lowpass=f=%.0f", high),
		)
	}

	// Measure the source (for reporting) and, when normalizing, the shaped
	// signal (for the gain) concurrently.
	var wg sync.WaitGroup
	var shaped AudioStats
	var shapedErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		result.InputStats, result.InputErr = AnalyzeAudio(ctx, opts.InputPath)
	}()
	if opts.Normalize {
		wg.Add(1)
		go func() {
			defer wg.Done()
			shaped, shapedErr = analyzeWithFilters(ctx, opts.InputPath, filters)
		}()
	}
	wg.Wait()

	if opts.Normalize {
		if shapedErr != nil {
			result.Error = fmt.Sprintf("could not measure audio level: %v", shapedErr)
			return result
		}
		filters = append(filters, BuildNormalizationFilters(shaped, opts.TargetDB)...)
	}

	args := []string{
		"-y",
		"-i", opts.InputPath,
		"-map", "0:a:0", // first audio stream only (drops cover art, video)
		"-af", strings.Join(filters, ","),
		"-ar", fmt.Sprintf("%d", format.SampleRate),
		"-ac", fmt.Sprintf("%d", format.Channels),
		"-c:a", format.Codec,
		"-map_metadata", "-1",
		"-fflags", "+bitexact",
		"-flags:a", "+bitexact",
	}
	args = append(args, format.ExtraArgs...)
	args = append(args, "-f", "wav", opts.OutputPath)

	result.FFmpegCmd = "ffmpeg " + strings.Join(args, " ")

	output, err := runFFmpeg(ctx, args...)
	if err != nil {
		result.Error = fmt.Sprintf("ffmpeg error: %v\n%s", err, tail(output))
		return result
	}

	result.Success = true
	result.OutputPath = opts.OutputPath
	return result
}

func channelLayout(n int) string {
	if n == 2 {
		return "stereo"
	}
	return "mono"
}

// GetFormatList returns all available formats in display order.
func GetFormatList() []OutputFormat {
	return append([]OutputFormat(nil), formatList...)
}
