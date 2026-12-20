package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrefixTSQuery(t *testing.T) {
	tests := map[string]string{
		"dril":              "dril:*",
		"  cordless  dril ": "cordless & dril:*",
		"E2E-loan-1734":     "E2E & loan & 1734:*",
		"Дрель":             "Дрель:*",
		"õun":               "õun:*",
		// tsquery syntax in user input is stripped, never parsed.
		"a & !b | c:* (d)'": "a & b & c & d:*",
		"":                  "",
		" & | ! ":           "",
	}
	for in, want := range tests {
		assert.Equal(t, want, prefixTSQuery(in), "input %q", in)
	}
}
