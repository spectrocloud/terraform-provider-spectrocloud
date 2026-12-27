package spectrocloud

import (
	"testing"

	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
)

func TestFlattenFilterGroup(t *testing.T) {
	tests := []struct {
		name   string
		input  *models.V1TagFilterGroup
		output []interface{}
	}{
		{
			name:   "nil filter group",
			input:  nil,
			output: []interface{}{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := flattenFilterGroup(tt.input)
			assert.Equal(t, tt.output, result)
		})
	}
}
