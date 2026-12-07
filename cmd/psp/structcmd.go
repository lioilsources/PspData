package main

import (
	"fmt"

	"pspdata/internal/llm"
)

// exportStruct and importStruct are implemented with UC38 (class A, plan 1 §9.3).
func exportStruct(out string) error {
	return fmt.Errorf("llm export --kind struct: not implemented yet")
}

func importStruct(items map[string]llm.Item, outs []llm.Output, prompt string) error {
	return fmt.Errorf("llm import for %s: not implemented yet", prompt)
}
