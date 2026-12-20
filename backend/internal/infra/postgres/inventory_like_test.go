package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLikePatterns(t *testing.T) {
	// Empty search must be a non-nil empty slice: ILIKE ALL ('{}') is true.
	assert.Equal(t, []string{}, likePatterns("  "))
	assert.Equal(t, []string{"%cordless%", "%drill%"}, likePatterns(" cordless  drill "))
	// LIKE metacharacters match literally.
	assert.Equal(t, []string{"%50\\%%", "%a\\_b%", "%c\\\\d%"}, likePatterns("50% a_b c\\d"))
}
