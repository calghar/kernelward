package tools

import (
	"cmp"
	"fmt"

	"github.com/calghar/kernelward/internal/config"
)

// bytesPerToken is the token estimate used for every budget; approximate, documented as bytes/4.
const bytesPerToken = 4

// Budget is the size limit of one response in tokens: min(max_tokens argument, server ceiling).
type Budget struct {
	Tokens    int
	Requested int // the max_tokens argument; 0 when the profile default applied
}

// Budget resolves a max_tokens argument; 0 selects the profile default.
func (d *Deps) Budget(maxTokens int) (Budget, error) {
	if maxTokens != 0 && maxTokens < config.MinTokens {
		return Budget{}, fmt.Errorf("max_tokens: %d is below the minimum %d; use %d or more, "+
			"or omit max_tokens for the profile default %d", maxTokens, config.MinTokens, config.MinTokens,
			d.Profile.MaxTokens)
	}
	tokens := min(cmp.Or(maxTokens, d.Profile.MaxTokens), d.Profile.MaxResponseTokens)
	return Budget{Tokens: tokens, Requested: maxTokens}, nil
}

// Clamped reports whether the server ceiling lowered the requested budget.
func (b Budget) Clamped() bool { return b.Requested > b.Tokens }

// Bytes is the budget in bytes.
func (b Budget) Bytes() int { return b.Tokens * bytesPerToken }
