// Package llm_prompts embeds the versioned prompts. A prompt is never edited after a run
// used it; a changed prompt gets a new version suffix.
package llm_prompts

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed *.md
var files embed.FS

// Get returns the system prompt for a name such as "extract-v1".
func Get(name string) (string, error) {
	b, err := files.ReadFile(name + ".md")
	if err != nil {
		return "", fmt.Errorf("prompt %q: %w", name, err)
	}
	return strings.TrimSpace(string(b)), nil
}
