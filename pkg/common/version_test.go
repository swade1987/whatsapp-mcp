package common

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVersion(t *testing.T) {
	assert.Equal(t, "whatsapp-mcp", NAME)
	assert.Equal(t, "v0.0.0-dev", SUMMARY)
}
