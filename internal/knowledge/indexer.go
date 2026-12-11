package knowledge

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"
)

// UpdateStats describes what one index build did.
type UpdateStats struct {
	Files   int // files currently indexed
	Indexed int // files (re)read in this build
	Skipped int // files whose mtime and size were unchanged
	Removed int // files dropped because they disappeared
}

// Indexer builds and incrementally refreshes a project index. An empty
// StoreDir uses IndexDir(root).
type Indexer struct {
	Root         string
	StoreDir     string
	MaxFileBytes int64
}

// NewIndexer returns an indexer for root storing under the default location.
func NewIndexer(root string) *Indexer {
	return &Indexer{Root: root, MaxFileBytes: MaxFileBytes}
}

// NewIndexerAt returns an indexer that stores index.json in storeDir. It is
// primarily useful for tests and alternate homes.
func NewIndexerAt(root, storeDir string) *Indexer {
	return &Indexer{Root: root, StoreDir: storeDir, MaxFileBytes: MaxFileBytes}
}

func (ix *Indexer) dir() (string, error) {
	if strings.TrimSpace(ix.StoreDir) != "" {
		return ix.StoreDir, nil
	}
	return IndexDir(ix.Root)
}

// Build walks the project and returns the refreshed index. When force is
// false, files whose size and mtime match the previous index are reused.
// A missing or corrupt previous index is rebuilt from scratch.
func (ix *Indexer) Build(ctx context.Context, force bool) (*Index, UpdateStats, error) {
	var stats UpdateStats
	root, err := filepath.Abs(ix.Root)
	if err != nil {
		return nil, stats, err
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, stats, err
	}
	if !info.IsDir() {
		return nil, stats, errors.New("knowledge: root is not a directory")
	}
	dir, err := ix.dir()
	if err != nil {
		return nil, stats, err
	}
	storeAbs, err := filepath.Abs(dir)
	if err != nil {
		return nil, stats, err
	}
	storeAbs = filepath.Clean(storeAbs)
	maxBytes := ix.MaxFileBytes
	if maxBytes <= 0 {
		maxBytes = MaxFileBytes
	}

	old, oldErr := LoadIndex(dir)
	var oldFiles map[string]FileRecord
	var oldChunks map[string][]Chunk
	if oldErr == nil {
		oldFiles = make(map[string]FileRecord, len(old.Files))
		for _, f := range old.Files {
			oldFiles[f.Path] = f
		}
		oldChunks = make(map[string][]Chunk, len(old.Files))
		for _, c := range old.Chunks {
			oldChunks[c.Path] = append(oldChunks[c.Path], c)
		}
	}

	records := make(map[string]FileRecord)
	chunks := make(map[string][]Chunk)
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != root && (excludedDir(d.Name()) || samePath(p, storeAbs)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !supportedFile(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxBytes {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		rec := FileRecord{Path: rel, Size: info.Size(), ModTime: info.ModTime().UnixNano()}
		if prev, ok := oldFiles[rel]; !force && ok && prev.Size == rec.Size && prev.ModTime == rec.ModTime {
			records[rel] = rec
			chunks[rel] = oldChunks[rel]
			stats.Skipped++
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if !looksText(data) {
			return nil
		}
		records[rel] = rec
		chunks[rel] = chunkFile(rel, string(data))
		stats.Indexed++
		return nil
	})
	if walkErr != nil {
		return nil, stats, walkErr
	}

	paths := make([]string, 0, len(records))
	for path := range records {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	out := &Index{Root: root, Files: make([]FileRecord, 0, len(paths))}
	for _, path := range paths {
		out.Files = append(out.Files, records[path])
	}
	for _, path := range paths {
		out.Chunks = append(out.Chunks, chunks[path]...)
	}
	stats.Files = len(paths)
	if old != nil {
		for _, f := range old.Files {
			if _, ok := records[f.Path]; !ok {
				stats.Removed++
			}
		}
	}
	if err := out.Save(dir); err != nil {
		return nil, stats, err
	}
	return out, stats, nil
}

// looksText rejects NUL-containing or invalid UTF-8 content.
func looksText(data []byte) bool {
	const sniff = 8000
	head := data
	if len(head) > sniff {
		head = head[:sniff]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	return utf8.Valid(data)
}

type chunkLine struct {
	number int
	text   string
}

type chunkSection struct {
	heading     string
	headingLine int
	body        []chunkLine
}

// chunkFile splits a document into heading-based chunks, then splits long
// sections into overlapping windows.
func chunkFile(path, content string) []Chunk {
	content = strings.TrimPrefix(content, "\ufeff")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	var sections []chunkSection
	current := chunkSection{}
	for i, raw := range strings.Split(content, "\n") {
		line := strings.TrimRight(raw, " \t")
		number := i + 1
		if heading := headingText(line); heading != "" {
			sections = append(sections, current)
			current = chunkSection{heading: heading, headingLine: number}
			continue
		}
		current.body = append(current.body, chunkLine{number: number, text: line})
	}
	sections = append(sections, current)

	var out []Chunk
	for _, section := range sections {
		out = append(out, chunkSectionLines(path, section)...)
	}
	return out
}

func chunkSectionLines(path string, section chunkSection) []Chunk {
	var out []Chunk
	first := true
	appendChunk := func(startLine int, heading, text string) {
		out = append(out, Chunk{Path: path, StartLine: startLine, Heading: heading, Text: text})
	}
	emit := func(lines []chunkLine) {
		text := strings.TrimSpace(joinLines(lines))
		heading := section.heading
		if text == "" {
			if heading == "" {
				return
			}
			text = heading
		}
		startLine := lines[0].number
		if first && heading != "" {
			startLine = section.headingLine
		}
		appendChunk(startLine, heading, text)
		first = false
	}

	lines := section.body
	if len(lines) == 0 {
		if section.heading != "" {
			appendChunk(section.headingLine, section.heading, section.heading)
		}
		return out
	}

	for i := 0; i < len(lines); {
		j := i
		size := 0
		for j < len(lines) {
			add := len([]rune(lines[j].text))
			if j > i {
				add++
			}
			if size+add > ChunkMaxRunes {
				break
			}
			size += add
			j++
		}
		if j == i {
			// A single line longer than the limit: split it by runes.
			runes := []rune(lines[i].text)
			for start := 0; start < len(runes); {
				end := start + ChunkMaxRunes
				if end > len(runes) {
					end = len(runes)
				}
				startLine := lines[i].number
				if first && section.heading != "" {
					startLine = section.headingLine
				}
				appendChunk(startLine, section.heading, strings.TrimSpace(string(runes[start:end])))
				first = false
				if end == len(runes) {
					break
				}
				start = end - ChunkOverlapRunes
			}
			i++
			continue
		}
		emit(lines[i:j])
		if j >= len(lines) {
			break
		}
		next := j
		overlap := 0
		for next > i {
			add := len([]rune(lines[next-1].text))
			if next < j {
				add++
			}
			if overlap+add > ChunkOverlapRunes {
				break
			}
			overlap += add
			next--
		}
		if next <= i {
			next = i + 1
		}
		i = next
	}
	return out
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func joinLines(lines []chunkLine) string {
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line.text)
	}
	return b.String()
}

// headingText recognizes an ATX markdown heading. It is applied to every
// supported file type so notes and specs share one chunking rule.
func headingText(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return ""
	}
	if !strings.HasPrefix(trimmed, "#") {
		return ""
	}
	rest := strings.TrimLeft(trimmed, "#")
	level := len(trimmed) - len(rest)
	if level == 0 || level > 6 {
		return ""
	}
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return ""
	}
	return strings.TrimSpace(rest)
}
