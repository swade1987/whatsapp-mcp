package backup

import "path/filepath"

// NoTranscriptionFile is the file in the state directory that turns voice note transcription off
// for backups run without --max-transcriptions, which includes every run of the hourly job: its
// launcher passes no flags. Only its presence matters. `whatsapp-mcp setup --no-backup-transcription`
// creates it and `--backup-transcription` removes it.
const NoTranscriptionFile = "no-backup-transcription"

// NoTranscriptionPath is NoTranscriptionFile's path in stateDir.
func NoTranscriptionPath(stateDir string) string { return filepath.Join(stateDir, NoTranscriptionFile) }
