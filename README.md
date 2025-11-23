# talk2html

Converts YouTube videos of talks/conferences/panels into an HTML page that you can read, with text on the right and framegrabs on the left.

## Prerequisites

You'll need the following installed on your system:

- **yt-dlp** - YouTube video downloader
- **ffmpeg** - Video frame extraction
- **Whisper** (optional) - For local transcription of the video. Produces higher quality text.

### Installing Prerequisites

**macOS (Homebrew):**
```shell
brew install go yt-dlp ffmpeg

# Optional: install whisper
brew openai-whisper
```

**Ubuntu/Debian:**
```shell
sudo apt install golang yt-dlp ffmpeg

# Optional: install Whisper
pip install openai-whisper
```

## Installation

```shell
go install github.com/saranrapjs/talk2html
```

## Usage

```shell
talk2html https://www.youtube.com/watch?v=VIDEO_ID
```
