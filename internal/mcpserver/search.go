package mcpserver

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RCADocument represents a parsed RCA markdown file.
type RCADocument struct {
	Filename string
	Date     string
	Cluster  string
	Severity string
	Title    string
	Content  string
}

// RCAIndex holds all loaded RCA documents for searching.
type RCAIndex struct {
	documents []RCADocument
	dir       string
}

// NewRCAIndex creates an index by loading RCA files from the given directory.
func NewRCAIndex(dir string) (*RCAIndex, error) {
	idx := &RCAIndex{dir: dir}
	if err := idx.load(); err != nil {
		return nil, err
	}
	return idx, nil
}

func (idx *RCAIndex) load() error {
	entries, err := os.ReadDir(idx.dir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		doc, err := parseRCAFile(filepath.Join(idx.dir, entry.Name()))
		if err != nil {
			continue
		}
		idx.documents = append(idx.documents, doc)
	}
	return nil
}

var (
	titleRe    = regexp.MustCompile(`^#\s+RCA:\s*(.+)$`)
	dateRe     = regexp.MustCompile(`^\*\*Date:\*\*\s*(.+)$`)
	clusterRe  = regexp.MustCompile(`^\*\*Cluster:\*\*\s*(.+)$`)
	severityRe = regexp.MustCompile(`^\*\*Severity:\*\*\s*(.+)$`)
)

func parseRCAFile(path string) (RCADocument, error) {
	f, err := os.Open(path)
	if err != nil {
		return RCADocument{}, err
	}
	defer f.Close()

	doc := RCADocument{Filename: filepath.Base(path)}
	var content strings.Builder
	scanner := bufio.NewScanner(f)

	for scanner.Scan() {
		line := scanner.Text()
		content.WriteString(line)
		content.WriteString("\n")

		if m := titleRe.FindStringSubmatch(line); m != nil {
			doc.Title = strings.TrimSpace(m[1])
		} else if m := dateRe.FindStringSubmatch(line); m != nil {
			doc.Date = strings.TrimSpace(m[1])
		} else if m := clusterRe.FindStringSubmatch(line); m != nil {
			doc.Cluster = strings.TrimSpace(m[1])
		} else if m := severityRe.FindStringSubmatch(line); m != nil {
			doc.Severity = strings.TrimSpace(m[1])
		}
	}

	doc.Content = content.String()
	return doc, scanner.Err()
}

// Search performs case-insensitive keyword search across RCA documents.
func (idx *RCAIndex) Search(query, cluster, severity string) []RCADocument {
	query = strings.ToLower(query)
	var results []RCADocument

	for _, doc := range idx.documents {
		if cluster != "" && !strings.EqualFold(doc.Cluster, cluster) {
			continue
		}
		if severity != "" && !strings.EqualFold(doc.Severity, severity) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(doc.Content), query) {
			continue
		}
		results = append(results, doc)
	}
	return results
}

// Get retrieves a specific RCA document by filename.
func (idx *RCAIndex) Get(filename string) (RCADocument, bool) {
	for _, doc := range idx.documents {
		if doc.Filename == filename {
			return doc, true
		}
	}
	return RCADocument{}, false
}

// List returns RCA documents with optional filtering.
func (idx *RCAIndex) List(cluster, severity string, limit int) []RCADocument {
	var results []RCADocument

	for _, doc := range idx.documents {
		if cluster != "" && !strings.EqualFold(doc.Cluster, cluster) {
			continue
		}
		if severity != "" && !strings.EqualFold(doc.Severity, severity) {
			continue
		}
		results = append(results, doc)
		if limit > 0 && len(results) >= limit {
			break
		}
	}
	return results
}
