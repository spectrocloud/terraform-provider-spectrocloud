package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fixedSchemaServer struct {
	tfprotov5.ProviderServer
}

func (fixedSchemaServer) GetProviderSchema(context.Context, *tfprotov5.GetProviderSchemaRequest) (*tfprotov5.GetProviderSchemaResponse, error) {
	inner := &tfprotov5.SchemaBlock{BlockTypes: []*tfprotov5.SchemaNestedBlock{{TypeName: "leaf", Nesting: tfprotov5.SchemaNestedBlockNestingModeList, Block: &tfprotov5.SchemaBlock{}}}}
	outer := &tfprotov5.SchemaBlock{BlockTypes: []*tfprotov5.SchemaNestedBlock{{TypeName: "mid", Nesting: tfprotov5.SchemaNestedBlockNestingModeList, Block: inner}}}
	return &tfprotov5.GetProviderSchemaResponse{
		ResourceSchemas:   map[string]*tfprotov5.Schema{"r": {Block: outer}},
		DataSourceSchemas: map[string]*tfprotov5.Schema{"d": {Block: outer}},
	}, nil
}

func TestBlockLimitServer(t *testing.T) {
	limits := []blockLimit{
		{kind: dataSourceLimit, typeName: "d", path: "mid", min: 0, max: 1},
		{kind: resourceLimit, typeName: "r", path: "mid.leaf", min: 1, max: 3},
	}
	resp, err := withBlockLimits(func() tfprotov5.ProviderServer { return fixedSchemaServer{} }, limits)().
		GetProviderSchema(context.Background(), &tfprotov5.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, resp.Diagnostics)

	mid := resp.DataSourceSchemas["d"].Block.BlockTypes[0]
	assert.EqualValues(t, 0, mid.MinItems)
	assert.EqualValues(t, 1, mid.MaxItems)
	leaf := resp.ResourceSchemas["r"].Block.BlockTypes[0].Block.BlockTypes[0]
	assert.EqualValues(t, 1, leaf.MinItems)
	assert.EqualValues(t, 3, leaf.MaxItems)
}

func TestBlockLimitServerReportsUnknownBlock(t *testing.T) {
	limits := []blockLimit{
		{kind: dataSourceLimit, typeName: "d", path: "nope", max: 1},
		{kind: resourceLimit, typeName: "missing", path: "mid", max: 1},
	}
	resp, err := withBlockLimits(func() tfprotov5.ProviderServer { return fixedSchemaServer{} }, limits)().
		GetProviderSchema(context.Background(), &tfprotov5.GetProviderSchemaRequest{})
	require.NoError(t, err)
	assert.Len(t, resp.Diagnostics, 2)
}

// Every declared limit must name a block that exists, or the provider schema is invalid.
func TestFrameworkBlockLimitsAreValid(t *testing.T) {
	servers := ProviderServers("test", false)
	resp, err := servers[0]().GetProviderSchema(context.Background(), &tfprotov5.GetProviderSchemaRequest{})
	require.NoError(t, err)
	assert.Empty(t, resp.Diagnostics)
}
