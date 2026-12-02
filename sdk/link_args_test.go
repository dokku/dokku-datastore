package sdk

import (
	"slices"
	"testing"
)

func TestLinkQuerystringArgs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected []string
	}{
		{
			name:     "a separate value",
			args:     []string{"link", "postgres", "lollipop", "app", "-q", "sslmode=require"},
			expected: []string{"link", "postgres", "lollipop", "app", "--querystring", "sslmode=require"},
		},
		{
			name:     "an equals sign",
			args:     []string{"link", "postgres", "lollipop", "app", "-q=sslmode=require"},
			expected: []string{"link", "postgres", "lollipop", "app", "--querystring=sslmode=require"},
		},
		{
			name:     "an attached value",
			args:     []string{"link", "postgres", "lollipop", "app", "-qsslmode=require"},
			expected: []string{"link", "postgres", "lollipop", "app", "--querystring=sslmode=require"},
		},
		{
			name:     "framework flags before the command",
			args:     []string{"--no-color", "link", "postgres", "lollipop", "app", "-q", "a=b"},
			expected: []string{"--no-color", "link", "postgres", "lollipop", "app", "--querystring", "a=b"},
		},
		{
			name:     "after the end of the flags",
			args:     []string{"link", "postgres", "lollipop", "app", "--", "-q"},
			expected: []string{"link", "postgres", "lollipop", "app", "--", "-q"},
		},
		{
			name:     "another command",
			args:     []string{"list", "postgres", "-q"},
			expected: []string{"list", "postgres", "-q"},
		},
		{
			name:     "the long flags",
			args:     []string{"link", "postgres", "lollipop", "app", "--quiet", "--querystring", "a=b"},
			expected: []string{"link", "postgres", "lollipop", "app", "--quiet", "--querystring", "a=b"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if actual := linkQuerystringArgs(test.args); !slices.Equal(actual, test.expected) {
				t.Errorf("expected %q, got %q", test.expected, actual)
			}
		})
	}
}
