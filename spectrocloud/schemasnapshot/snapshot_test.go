package schemasnapshot

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleResponse() *tfprotov5.GetProviderSchemaResponse {
	return &tfprotov5.GetProviderSchemaResponse{
		Provider: &tfprotov5.Schema{Block: &tfprotov5.SchemaBlock{Attributes: []*tfprotov5.SchemaAttribute{
			{Name: "host", Type: tftypes.String, Optional: true},
			{Name: "api_key", Type: tftypes.String, Optional: true, Sensitive: true},
		}}},
		ResourceSchemas: map[string]*tfprotov5.Schema{
			"x_thing": {Version: 2, Block: &tfprotov5.SchemaBlock{
				Attributes: []*tfprotov5.SchemaAttribute{
					{Name: "id", Type: tftypes.String, Computed: true, Optional: true},
					{Name: "tags", Type: tftypes.Map{ElementType: tftypes.String}, Optional: true},
				},
				BlockTypes: []*tfprotov5.SchemaNestedBlock{{
					TypeName: "pack", Nesting: tfprotov5.SchemaNestedBlockNestingModeList, MinItems: 1, MaxItems: 5,
					Block: &tfprotov5.SchemaBlock{
						Attributes: []*tfprotov5.SchemaAttribute{{Name: "name", Type: tftypes.String, Required: true}},
						BlockTypes: []*tfprotov5.SchemaNestedBlock{{
							TypeName: "manifest", Nesting: tfprotov5.SchemaNestedBlockNestingModeSet,
							Block: &tfprotov5.SchemaBlock{Attributes: []*tfprotov5.SchemaAttribute{
								{Name: "secret", Type: tftypes.String, Optional: true, WriteOnly: true, Deprecated: true},
							}},
						}},
					},
				}},
			}},
		},
		DataSourceSchemas: map[string]*tfprotov5.Schema{
			"x_thing": {Block: &tfprotov5.SchemaBlock{Attributes: []*tfprotov5.SchemaAttribute{
				{Name: "name", Type: tftypes.String, Required: true},
			}}},
		},
	}
}

func TestRender(t *testing.T) {
	got := Render(sampleResponse())

	assert.Contains(t, got, "provider :: host | String optional\n")
	assert.Contains(t, got, "provider :: api_key | String optional,sensitive\n")
	assert.Contains(t, got, "resource x_thing :: @version | 2\n")
	assert.Contains(t, got, "resource x_thing :: tags | Map[String] optional\n")
	assert.Contains(t, got, "resource x_thing :: pack{} | list min=1 max=5\n")
	assert.Contains(t, got, "resource x_thing :: pack.name | String required\n")
	assert.Contains(t, got, "resource x_thing :: pack.manifest{} | set min=0 max=0\n")
	assert.Contains(t, got, "resource x_thing :: pack.manifest.secret | String optional,deprecated,write_only\n")
	assert.Contains(t, got, "data_source x_thing :: @version | 0\n")
}

func TestRenderIsDeterministic(t *testing.T) {
	first := Render(sampleResponse())
	for i := 0; i < 20; i++ {
		require.Equal(t, first, Render(sampleResponse()))
	}
}

func TestRenderIgnoresDescriptions(t *testing.T) {
	a, b := sampleResponse(), sampleResponse()
	b.Provider.Block.Attributes[0].Description = "a different description"
	assert.Equal(t, Render(a), Render(b))
}

func TestDiff(t *testing.T) {
	base := Render(sampleResponse())

	assert.Nil(t, Diff(base, base))

	changed := sampleResponse()
	changed.ResourceSchemas["x_thing"].Block.Attributes[1].Optional = false
	changed.ResourceSchemas["x_thing"].Block.Attributes[1].Computed = true
	changed.ResourceSchemas["x_thing"].Version = 3
	delete(changed.DataSourceSchemas, "x_thing")
	changed.Provider.Block.Attributes = append(changed.Provider.Block.Attributes,
		&tfprotov5.SchemaAttribute{Name: "trace", Type: tftypes.Bool, Optional: true})

	diff := Diff(base, Render(changed))
	assert.Contains(t, diff, "changed: resource x_thing :: tags (Map[String] optional -> Map[String] computed)")
	assert.Contains(t, diff, "changed: resource x_thing :: @version (2 -> 3)")
	assert.Contains(t, diff, "removed: data_source x_thing :: name (was String required)")
	assert.Contains(t, diff, "removed: data_source x_thing :: @version (was 0)")
	assert.Contains(t, diff, "added: provider :: trace (Bool optional)")
	assert.Len(t, diff, 5)
}

type fakeServer struct {
	tfprotov5.ProviderServer
	resp *tfprotov5.GetProviderSchemaResponse
}

func (f fakeServer) GetProviderSchema(context.Context, *tfprotov5.GetProviderSchemaRequest) (*tfprotov5.GetProviderSchemaResponse, error) {
	return f.resp, nil
}

func TestFromServer(t *testing.T) {
	got, err := FromServer(context.Background(), fakeServer{resp: sampleResponse()})
	require.NoError(t, err)
	assert.Equal(t, Render(sampleResponse()), got)

	bad := sampleResponse()
	bad.Diagnostics = []*tfprotov5.Diagnostic{{Severity: tfprotov5.DiagnosticSeverityError, Summary: "boom"}}
	_, err = FromServer(context.Background(), fakeServer{resp: bad})
	assert.ErrorContains(t, err, "boom")
}
