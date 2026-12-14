// Package blender provides the launcher's offline Blender reference library.
package blender

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// The reviewed Markdown is data, never installed in an assistant's skill
// directories. See README.md for provenance and the review scope.
//
//go:embed guides/*/SKILL.md guides/*/references/*.md guides/references/*.md guides/LICENSE
var guides embed.FS

type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Skills searches the names, descriptions and trigger words in the pinned
// snapshot. Its front matter uses one plain line per field.
func Skills(query string) ([]Skill, error) {
	names, err := fs.Glob(guides, "guides/*/SKILL.md")
	if err != nil {
		return nil, err
	}
	matches := []Skill{}
	query = strings.ToLower(strings.TrimSpace(query))
	for _, filename := range names {
		header, _, err := readGuide(filename)
		if err != nil {
			return nil, err
		}
		var skill Skill
		var triggers string
		for line := range strings.Lines(header) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			switch key {
			case "name":
				skill.Name = value
			case "description":
				skill.Description = value
			case "triggers":
				triggers = value
			}
		}
		if strings.Contains(strings.ToLower(skill.Name+" "+skill.Description+" "+triggers), query) {
			matches = append(matches, skill)
		}
	}
	return matches, nil
}

// Guide accepts a skill name or an exact path within the embedded snapshot.
// The caller can read the license and shared or skill-specific references.
func Guide(name string) (string, error) {
	filename := name
	if name != "LICENSE" && !strings.Contains(name, "/") {
		filename += "/SKILL.md"
	}
	_, text, err := readGuide("guides/" + filename)
	if err != nil {
		return "", fmt.Errorf("no Blender reference %q. Run collab blender skills to list the available skills", name)
	}
	if filename == "references/mcp-tools.md" {
		heading, body, _ := strings.Cut(text, "\n")
		text = heading + "\n\n> Ask for explicit permission before using external providers, uploading data or spending credits. Check costs and licensing first.\n" + body
	}
	return text, nil
}

func readGuide(filename string) (header, body string, err error) {
	b, err := guides.ReadFile(filename)
	if err != nil {
		return "", "", err
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		header, text, _ = strings.Cut(rest, "\n---\n")
	}
	return header, strings.TrimSpace(text), nil
}
