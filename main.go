package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// TranscriptSegment represents a text segment in the transcript
type TranscriptSegment struct {
	UTF8 string `json:"utf8"`
}

// TranscriptEvent represents a single event in the transcript
type TranscriptEvent struct {
	TStartMs    float64              `json:"tStartMs"`
	DDurationMs float64              `json:"dDurationMs"`
	Segs        []TranscriptSegment  `json:"segs"`
}

// Transcript represents the full transcript JSON structure (YouTube format)
type Transcript struct {
	Events []TranscriptEvent `json:"events"`
}

// WhisperSegment represents a segment in Whisper's JSON output
type WhisperSegment struct {
	ID    int     `json:"id"`
	Seek  int     `json:"seek"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// WhisperTranscript represents Whisper's JSON output structure
type WhisperTranscript struct {
	Text     string           `json:"text"`
	Segments []WhisperSegment `json:"segments"`
}

// Segment represents a parsed transcript segment with timing
type Segment struct {
	Start float64
	End   float64
	Text  string
}

// FrameData represents a frame and its associated transcript
type FrameData struct {
	FramePath      string
	Timestamp      string
	TimestampURL   string
	TranscriptText string
	HasTranscript  bool
}

// TemplateData represents the data passed to the HTML template
type TemplateData struct {
	Title  string
	URL    string
	Frames []FrameData
}

// Converter handles the YouTube to HTML conversion
type Converter struct {
	URL            string
	OutputDir      string
	FrameInterval  int
	UseWhisper     bool
	VideoPath      string
	TranscriptData *Transcript
	WhisperData    *WhisperTranscript
	Frames         []string
}

// NewConverter creates a new converter instance
func NewConverter(url, outputDir string, frameInterval int, useWhisper bool) *Converter {
	return &Converter{
		URL:           url,
		OutputDir:     outputDir,
		FrameInterval: frameInterval,
		UseWhisper:    useWhisper,
		Frames:        []string{},
	}
}

// Run executes the full conversion process
func (c *Converter) Run() error {
	fmt.Printf("Processing YouTube URL: %s\n", c.URL)

	if err := os.MkdirAll(c.OutputDir, 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	if err := c.DownloadVideo(); err != nil {
		return err
	}

	// Generate or download transcript
	if c.UseWhisper {
		if err := c.GenerateWhisperTranscript(); err != nil {
			// Non-fatal error, continue without transcript
			fmt.Printf("⚠ Warning: %v\n", err)
		}
	} else {
		if err := c.DownloadTranscript(); err != nil {
			// Non-fatal error, continue without transcript
			fmt.Printf("⚠ Warning: %v\n", err)
		}
	}

	if err := c.ExtractFrames(); err != nil {
		return err
	}

	htmlPath, err := c.GenerateHTML()
	if err != nil {
		return err
	}

	fmt.Printf("\n✓ HTML generated successfully: %s\n", htmlPath)
	return nil
}

// DownloadVideo downloads the video using yt-dlp
func (c *Converter) DownloadVideo() error {
	fmt.Println("\nDownloading video...")

	// Check if video already exists
	extensions := []string{"mp4", "webm", "mkv"}
	for _, ext := range extensions {
		path := filepath.Join(c.OutputDir, fmt.Sprintf("video.%s", ext))
		if _, err := os.Stat(path); err == nil {
			c.VideoPath = path
			fmt.Printf("✓ Video already exists, skipping download: %s\n", path)
			return nil
		}
	}

	// Download video
	videoOutput := filepath.Join(c.OutputDir, "video.%(ext)s")
	cmd := exec.Command("yt-dlp",
		"-f", "best[ext=mp4]/best",
		"-o", videoOutput,
		c.URL,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to download video: %s", stderr.String())
	}

	for _, ext := range extensions {
		path := filepath.Join(c.OutputDir, fmt.Sprintf("video.%s", ext))
		if _, err := os.Stat(path); err == nil {
			c.VideoPath = path
			fmt.Printf("✓ Video downloaded: %s\n", path)
			return nil
		}
	}

	return fmt.Errorf("downloaded video file not found")
}

// DownloadTranscript downloads the transcript using yt-dlp
func (c *Converter) DownloadTranscript() error {
	fmt.Println("\nDownloading transcript...")

	// Check if transcript already exists
	pattern := filepath.Join(c.OutputDir, "transcript*.json3")
	matches, err := filepath.Glob(pattern)
	if err == nil && len(matches) > 0 {
		data, err := os.ReadFile(matches[0])
		if err != nil {
			return fmt.Errorf("failed to read transcript: %w", err)
		}

		var transcript Transcript
		if err := json.Unmarshal(data, &transcript); err != nil {
			return fmt.Errorf("failed to parse transcript: %w", err)
		}

		c.TranscriptData = &transcript
		fmt.Printf("✓ Transcript already exists, skipping download: %s\n", matches[0])
		return nil
	}

	transcriptOutput := filepath.Join(c.OutputDir, "transcript")
	cmd := exec.Command("yt-dlp",
		"--write-auto-sub",
		"--write-sub",
		"--sub-lang", "en",
		"--sub-format", "json3",
		"--skip-download",
		"-o", transcriptOutput,
		c.URL,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("could not download transcript: %s", stderr.String())
	}

	matches, err = filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return fmt.Errorf("no transcript found")
	}

	data, err := os.ReadFile(matches[0])
	if err != nil {
		return fmt.Errorf("failed to read transcript: %w", err)
	}

	var transcript Transcript
	if err := json.Unmarshal(data, &transcript); err != nil {
		return fmt.Errorf("failed to parse transcript: %w", err)
	}

	c.TranscriptData = &transcript
	fmt.Printf("✓ Transcript downloaded: %s\n", matches[0])
	return nil
}

// GenerateWhisperTranscript generates a transcript using Whisper CLI
func (c *Converter) GenerateWhisperTranscript() error {
	fmt.Println("\nGenerating transcript with Whisper...")

	if c.VideoPath == "" {
		return fmt.Errorf("no video file found")
	}

	whisperOutput := filepath.Join(c.OutputDir, "whisper_transcript.json")

	// Check if whisper transcript already exists
	if _, err := os.Stat(whisperOutput); err == nil {
		data, err := os.ReadFile(whisperOutput)
		if err != nil {
			return fmt.Errorf("failed to read whisper transcript: %w", err)
		}

		var whisperTranscript WhisperTranscript
		if err := json.Unmarshal(data, &whisperTranscript); err != nil {
			return fmt.Errorf("failed to parse whisper transcript: %w", err)
		}

		c.WhisperData = &whisperTranscript
		fmt.Printf("✓ Whisper transcript already exists, skipping generation: %s\n", whisperOutput)
		return nil
	}

	cmd := exec.Command("whisper",
		c.VideoPath,
		"--model", "base",
		"--output_format", "json",
		"--output_dir", c.OutputDir,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	fmt.Println("Running Whisper (this may take a while)...")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("whisper failed: %s", stderr.String())
	}

	// Whisper outputs as video.json (based on input filename)
	videoBaseName := filepath.Base(c.VideoPath)
	videoNameWithoutExt := videoBaseName[:len(videoBaseName)-len(filepath.Ext(videoBaseName))]
	whisperDefaultOutput := filepath.Join(c.OutputDir, videoNameWithoutExt+".json")

	// Rename to our standard name
	if err := os.Rename(whisperDefaultOutput, whisperOutput); err != nil {
		// Try to load from default location if rename fails
		whisperOutput = whisperDefaultOutput
	}

	// Load the generated transcript
	data, err := os.ReadFile(whisperOutput)
	if err != nil {
		return fmt.Errorf("failed to read whisper output: %w", err)
	}

	var whisperTranscript WhisperTranscript
	if err := json.Unmarshal(data, &whisperTranscript); err != nil {
		return fmt.Errorf("failed to parse whisper output: %w", err)
	}

	c.WhisperData = &whisperTranscript
	fmt.Printf("✓ Whisper transcript generated: %s\n", whisperOutput)
	return nil
}

// ExtractFrames extracts frames from the video using ffmpeg
func (c *Converter) ExtractFrames() error {
	fmt.Printf("\nExtracting frames every %d seconds...\n", c.FrameInterval)

	if c.VideoPath == "" {
		return fmt.Errorf("no video file found")
	}

	framesDir := filepath.Join(c.OutputDir, "frames")
	if err := os.MkdirAll(framesDir, 0755); err != nil {
		return fmt.Errorf("failed to create frames directory: %w", err)
	}

	framePattern := filepath.Join(framesDir, "frame_%04d.jpg")

	cmd := exec.Command("ffmpeg",
		"-i", c.VideoPath,
		"-vf", fmt.Sprintf("fps=1/%d", c.FrameInterval),
		"-q:v", "2",
		framePattern,
		"-y",
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to extract frames: %s", stderr.String())
	}

	// Get list of generated frames
	pattern := filepath.Join(framesDir, "frame_*.jpg")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return fmt.Errorf("failed to find frames: %w", err)
	}

	sort.Strings(matches)
	c.Frames = matches

	fmt.Printf("✓ Extracted %d frames\n", len(c.Frames))
	return nil
}

// ParseTranscriptSegments parses the transcript into segments
func (c *Converter) ParseTranscriptSegments() []Segment {
	// Use Whisper data if available
	if c.WhisperData != nil {
		var segments []Segment
		for _, seg := range c.WhisperData.Segments {
			text := strings.TrimSpace(seg.Text)
			if text != "" {
				segments = append(segments, Segment{
					Start: seg.Start,
					End:   seg.End,
					Text:  text,
				})
			}
		}
		return segments
	}

	// Fall back to YouTube transcript data
	if c.TranscriptData == nil {
		return []Segment{}
	}

	var segments []Segment

	for _, event := range c.TranscriptData.Events {
		if len(event.Segs) > 0 {
			startTime := event.TStartMs / 1000.0
			duration := event.DDurationMs / 1000.0

			var textParts []string
			for _, seg := range event.Segs {
				if seg.UTF8 != "" {
					textParts = append(textParts, seg.UTF8)
				}
			}

			text := strings.TrimSpace(strings.Join(textParts, ""))
			if text != "" {
				segments = append(segments, Segment{
					Start: startTime,
					End:   startTime + duration,
					Text:  text,
				})
			}
		}
	}

	return segments
}

// MatchTranscriptToFrames matches transcript segments to frames
func (c *Converter) MatchTranscriptToFrames() []FrameData {
	segments := c.ParseTranscriptSegments()
	var frameData []FrameData

	for i, frame := range c.Frames {
		frameTimeStart := float64(i * c.FrameInterval)
		frameTimeEnd := float64((i + 1) * c.FrameInterval)

		// Find all transcript segments that start within this frame's time window
		// Only match segments by their start time to avoid duplicates across frames
		var frameTexts []string
		for _, seg := range segments {
			if seg.Start >= frameTimeStart && seg.Start < frameTimeEnd {
				frameTexts = append(frameTexts, seg.Text)
			}
		}

		transcriptText := strings.Join(frameTexts, " ")

		// Format timestamp
		minutes := int(frameTimeStart) / 60
		seconds := int(frameTimeStart) % 60
		timestamp := fmt.Sprintf("%d:%02d", minutes, seconds)

		// Generate YouTube URL with timestamp
		timestampURL := c.GetYouTubeTimestampURL(int(frameTimeStart))

		// Get relative path for frame
		relPath, _ := filepath.Rel(c.OutputDir, frame)

		frameData = append(frameData, FrameData{
			FramePath:      relPath,
			Timestamp:      timestamp,
			TimestampURL:   timestampURL,
			TranscriptText: transcriptText,
			HasTranscript:  transcriptText != "",
		})
	}

	return frameData
}

// GetYouTubeTimestampURL generates a YouTube URL with timestamp
func (c *Converter) GetYouTubeTimestampURL(seconds int) string {
	separator := "?"
	if strings.Contains(c.URL, "?") {
		separator = "&"
	}
	return fmt.Sprintf("%s%st=%ds", c.URL, separator, seconds)
}

// GetVideoTitle gets the video title using yt-dlp
func (c *Converter) GetVideoTitle() string {
	cmd := exec.Command("yt-dlp", "--get-title", c.URL)

	var stdout bytes.Buffer
	cmd.Stdout = &stdout

	if err := cmd.Run(); err != nil {
		return "YouTube Video"
	}

	return strings.TrimSpace(stdout.String())
}

// GenerateHTML generates the HTML output
func (c *Converter) GenerateHTML() (string, error) {
	fmt.Println("\nGenerating HTML...")

	matched := c.MatchTranscriptToFrames()
	title := c.GetVideoTitle()

	data := TemplateData{
		Title:  title,
		URL:    c.URL,
		Frames: matched,
	}

	tmpl, err := template.New("html").Parse(htmlTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse template: %w", err)
	}

	htmlPath := filepath.Join(c.OutputDir, "index.html")
	f, err := os.Create(htmlPath)
	if err != nil {
		return "", fmt.Errorf("failed to create HTML file: %w", err)
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return "", fmt.Errorf("failed to execute template: %w", err)
	}

	return htmlPath, nil
}

const htmlTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>{{.Title}}</title>
    <style>
        * {
            margin: 0;
            padding: 0;
            box-sizing: border-box;
        }

        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Oxygen, Ubuntu, Cantarell, sans-serif;
            background: #f5f5f5;
            padding: 20px;
        }

        .container {
            max-width: 1400px;
            margin: 0 auto;
            background: white;
            box-shadow: 0 2px 10px rgba(0,0,0,0.1);
        }

        header {
            background: #1a1a1a;
            color: white;
            padding: 30px;
            text-align: center;
        }

        h1 {
            font-size: 2em;
            margin-bottom: 10px;
        }

        .source {
            color: #888;
            font-size: 0.9em;
        }

        .source a {
            color: #4a9eff;
            text-decoration: none;
        }

        .source a:hover {
            text-decoration: underline;
        }

        .content {
            display: flex;
            flex-direction: column;
        }

        .row {
            display: flex;
            border-bottom: 1px solid #e0e0e0;
            min-height: 200px;
        }

        .row:last-child {
            border-bottom: none;
        }

        .frame-column {
            flex: 0 0 50%;
            background: #000;
            display: flex;
            align-items: center;
            justify-content: center;
            padding: 20px;
        }

        .frame-column img {
            max-width: 100%;
            height: auto;
            display: block;
        }

        .transcript-column {
            flex: 0 0 50%;
            padding: 30px;
            display: flex;
            flex-direction: column;
            justify-content: center;
        }

        .timestamp {
            margin-bottom: 10px;
        }

        .timestamp a {
            color: #4a9eff;
            text-decoration: none;
            font-size: 0.85em;
            font-weight: 500;
            transition: color 0.2s;
        }

        .timestamp a:hover {
            color: #2d7ed8;
            text-decoration: underline;
        }

        .transcript-text {
            color: #333;
            line-height: 1.6;
            font-size: 1.05em;
        }

        .no-transcript {
            color: #999;
            font-style: italic;
        }

        @media (max-width: 768px) {
            .row {
                flex-direction: column;
            }

            .frame-column,
            .transcript-column {
                flex: 0 0 100%;
            }
        }
    </style>
</head>
<body>
    <div class="container">
        <header>
            <h1>{{.Title}}</h1>
            <p class="source">Source: <a href="{{.URL}}" target="_blank">{{.URL}}</a></p>
        </header>

        <div class="content">
            {{range .Frames}}
            <div class="row">
                <div class="frame-column">
                    <img src="{{.FramePath}}" alt="Frame at {{.Timestamp}}">
                </div>
                <div class="transcript-column">
                    <div class="timestamp"><a href="{{.TimestampURL}}" target="_blank">{{.Timestamp}}</a></div>
                    {{if .HasTranscript}}
                    <p class="transcript-text">{{.TranscriptText}}</p>
                    {{else}}
                    <p class="no-transcript">No transcript available for this segment</p>
                    {{end}}
                </div>
            </div>
            {{end}}
        </div>
    </div>
</body>
</html>
`

func main() {
	// Define command-line flags
	outputDir := flag.String("o", "output", "Output directory")
	interval := flag.Int("i", 20, "Frame capture interval in seconds")
	useWhisper := flag.Bool("whisper", false, "Use Whisper CLI for local transcription instead of YouTube transcripts")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "talk2html - Convert YouTube videos to HTML with synchronized transcripts\n\n")
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  %s [options] <youtube-url>\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Options:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		fmt.Fprintf(os.Stderr, "  %s https://www.youtube.com/watch?v=gFPwkOwaweo\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s -o my_output -i 30 https://www.youtube.com/watch?v=gFPwkOwaweo\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s -whisper https://www.youtube.com/watch?v=gFPwkOwaweo\n", os.Args[0])
	}

	flag.Parse()

	// Get URL from positional argument
	args := flag.Args()
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Error: YouTube URL is required")
		flag.Usage()
		os.Exit(1)
	}

	url := args[0]

	// Validate interval
	if *interval < 1 {
		fmt.Fprintln(os.Stderr, "Error: Interval must be at least 1 second")
		os.Exit(1)
	}

	// Run conversion
	converter := NewConverter(url, *outputDir, *interval, *useWhisper)
	if err := converter.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
