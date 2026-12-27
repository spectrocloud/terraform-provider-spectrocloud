package spectrocloud

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/tests/mockApiServer/routes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tplVar(name, value, strategy string, clusterIDs ...string) templateVariable {
	return templateVariable{Name: name, Value: value, AssignStrategy: strategy, ClusterIDs: clusterIDs}
}

func tplProfiles(profiles map[string][]templateVariable) templateProfiles {
	out := templateProfiles{}
	for id, vars := range profiles {
		out[id] = map[string]templateVariable{}
		for _, v := range vars {
			out[id][v.Name] = v
		}
	}
	return out
}

func TestPlanClusterTemplateProfileUpdate(t *testing.T) {
	base := tplProfiles(map[string][]templateVariable{
		"p1": {
			tplVar("type", "gp3", "cluster", "c1"),
			tplVar("policy", "Create", "cluster", "c1"),
			tplVar("region", "us-east-1", "all"),
		},
	})

	cases := []struct {
		name        string
		newProfiles templateProfiles
		wantPut     bool
		wantPatches []clusterTemplateVariablePatch
	}{
		{
			name:        "no change",
			newProfiles: base,
		},
		{
			name: "cluster value change patches only",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp4", "cluster", "c1"),
				tplVar("policy", "Create", "cluster", "c1"),
				tplVar("region", "us-east-1", "all"),
			}}),
			wantPatches: []clusterTemplateVariablePatch{{ProfileUID: "p1", Name: "type", Value: "gp4", ClusterIDs: []string{"c1"}}},
		},
		{
			name: "two value changes are two separate patches",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp4", "cluster", "c1"),
				tplVar("policy", "Delete", "cluster", "c1"),
				tplVar("region", "us-east-1", "all"),
			}}),
			wantPatches: []clusterTemplateVariablePatch{
				{ProfileUID: "p1", Name: "policy", Value: "Delete", ClusterIDs: []string{"c1"}},
				{ProfileUID: "p1", Name: "type", Value: "gp4", ClusterIDs: []string{"c1"}},
			},
		},
		{
			name: "all strategy value change needs put",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp3", "cluster", "c1"),
				tplVar("policy", "Create", "cluster", "c1"),
				tplVar("region", "us-west-2", "all"),
			}}),
			wantPut: true,
		},
		{
			name: "cluster_ids change needs put and patch",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp3", "cluster", "c1", "c2"),
				tplVar("policy", "Create", "cluster", "c1"),
				tplVar("region", "us-east-1", "all"),
			}}),
			wantPut:     true,
			wantPatches: []clusterTemplateVariablePatch{{ProfileUID: "p1", Name: "type", Value: "gp3", ClusterIDs: []string{"c1", "c2"}}},
		},
		{
			name: "added cluster variable needs put and patch",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp3", "cluster", "c1"),
				tplVar("policy", "Create", "cluster", "c1"),
				tplVar("region", "us-east-1", "all"),
				tplVar("csi", "ext4", "cluster", "c1"),
			}}),
			wantPut:     true,
			wantPatches: []clusterTemplateVariablePatch{{ProfileUID: "p1", Name: "csi", Value: "ext4", ClusterIDs: []string{"c1"}}},
		},
		{
			name: "removed variable needs put",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp3", "cluster", "c1"),
				tplVar("region", "us-east-1", "all"),
			}}),
			wantPut: true,
		},
		{
			name: "new profile is carried by put alone",
			newProfiles: tplProfiles(map[string][]templateVariable{"p2": {
				tplVar("type", "gp3", "cluster", "c1"),
			}}),
			wantPut: true,
		},
		{
			name: "cluster variable without cluster_ids is not patched",
			newProfiles: tplProfiles(map[string][]templateVariable{"p1": {
				tplVar("type", "gp9", "cluster"),
				tplVar("policy", "Create", "cluster", "c1"),
				tplVar("region", "us-east-1", "all"),
			}}),
			wantPut: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			put, patches := planClusterTemplateProfileUpdate(base, tc.newProfiles)
			assert.Equal(t, tc.wantPut, put)
			assert.Equal(t, tc.wantPatches, patches)
		})
	}
}

func TestMergeUnmanagedTemplateVariables(t *testing.T) {
	body := []*models.V1ClusterTemplateProfile{
		{UID: "p1", Variables: []*models.V1ClusterTemplateVariable{{Name: "type", Value: "gp4", AssignStrategy: "cluster"}}},
		{UID: "p-new"},
	}
	unmanaged := &models.V1ClusterTemplateVariable{Name: "csi", AssignStrategy: "cluster", Clusters: []*models.V1ClusterVariableValue{{UID: "c2"}}}
	server := []*models.V1ClusterTemplateProfile{
		{UID: "p1", Variables: []*models.V1ClusterTemplateVariable{
			{Name: "type", AssignStrategy: "cluster"},
			{Name: "removed", AssignStrategy: "cluster"},
			unmanaged,
		}},
	}
	// "removed" was managed in the previous state and dropped from config, so
	// it must stay removed; "csi" was never managed, so it is preserved.
	old := tplProfiles(map[string][]templateVariable{"p1": {
		tplVar("type", "gp3", "cluster", "c1"),
		tplVar("removed", "x", "cluster", "c1"),
	}})

	mergeUnmanagedTemplateVariables(body, server, old)

	require.Len(t, body[0].Variables, 2)
	assert.Equal(t, "type", body[0].Variables[0].Name)
	assert.Equal(t, "gp4", body[0].Variables[0].Value)
	assert.Same(t, unmanaged, body[0].Variables[1])
	assert.Empty(t, body[1].Variables)
}

func TestClusterStrategyVariableReadValue(t *testing.T) {
	cases := []struct {
		name     string
		prior    string
		docValue string
		ids      []string
		assigned map[string]string
		want     string
	}{
		{"all clusters match prior", "gp3", "", []string{"c1", "c2"}, map[string]string{"c1": "gp3", "c2": "gp3"}, "gp3"},
		{"one cluster differs shows drift", "gp3", "", []string{"c1", "c2"}, map[string]string{"c1": "gp3", "c2": "gp2"}, "gp2"},
		{"pending cluster shows empty", "gp4", "", []string{"c1"}, map[string]string{"c1": ""}, ""},
		{"unlisted clusters are ignored", "gp3", "", []string{"c1"}, map[string]string{"c1": "gp3", "c9": "other"}, "gp3"},
		{"no assignment info keeps prior", "gp3", "doc", []string{"c1"}, nil, "gp3"},
		{"import without prior reads assignment", "", "", []string{"c1"}, map[string]string{"c1": "ext4"}, "ext4"},
		{"import without any info reads document", "", "doc", []string{"c1"}, nil, "doc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, clusterStrategyVariableReadValue(tc.prior, tc.docValue, tc.ids, tc.assigned))
		})
	}
}

func recorderTemplate(t *testing.T) []*models.V1ClusterTemplateProfile {
	t.Helper()
	c := castV1Client(t, unitTestMockAPIClient)
	tmpl, err := c.GetClusterConfigTemplate(routes.ClusterConfigTemplateRecorderUID)
	require.NoError(t, err)
	return tmpl.Spec.Profiles
}

// templateProfileSet builds a cluster_profile set of the model, each profile with its variables.
func templateProfileSet(t *testing.T, profiles map[string][]clusterTemplateVariableModel) types.Set {
	t.Helper()
	ctx := context.Background()
	out := []clusterTemplateProfileModel{}
	for id, vars := range profiles {
		variables, diags := modelSet(ctx, clusterTemplateVariableAttrTypes, vars)
		requireNoResourceDiags(t, diags)
		out = append(out, clusterTemplateProfileModel{ID: types.StringValue(id), Variables: variables})
	}
	set, diags := modelSet(ctx, clusterTemplateProfileAttrTypes, out)
	requireNoResourceDiags(t, diags)
	return set
}

func templateVarModel(name, value, strategy string, clusterIDs ...string) clusterTemplateVariableModel {
	m := clusterTemplateVariableModel{
		Name: types.StringValue(name), Value: types.StringValue(value), AssignStrategy: types.StringValue(strategy),
		ClusterIDs: types.SetNull(types.StringType),
	}
	if len(clusterIDs) > 0 {
		set, _ := stringSet(context.Background(), clusterIDs)
		m.ClusterIDs = set
	}
	return m
}

func stateVariables(t *testing.T, set types.Set) map[string]string {
	t.Helper()
	profiles, diags := decodeSet[clusterTemplateProfileModel](context.Background(), set)
	requireNoResourceDiags(t, diags)
	require.Len(t, profiles, 1)
	variables, diags := decodeSet[clusterTemplateVariableModel](context.Background(), profiles[0].Variables)
	requireNoResourceDiags(t, diags)
	out := map[string]string{}
	for _, v := range variables {
		out[v.Name.ValueString()] = v.Value.ValueString()
	}
	return out
}

// Read keeps only the variables in state and reads "cluster"-strategy values
// from the per-cluster assignments: "type" is assigned gp3 (matches), while
// "policy" is still pending on its cluster, so it reads back empty and the
// plan shows the value to set. "csi" is not managed and is dropped.
func TestFlattenClusterTemplateProfilesForState_KeepsOnlyManagedVariables(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)
	prior := templateProfileSet(t, map[string][]clusterTemplateVariableModel{routes.ClusterConfigTemplateRecorderProfileUID: {
		templateVarModel("type", "gp3", "cluster", "cid-1"),
		templateVarModel("policy", "Create", "cluster", "cid-1"),
	}})

	set, diags := flattenClusterTemplateProfilesForState(context.Background(), c, routes.ClusterConfigTemplateRecorderUID, recorderTemplate(t), prior, explicitEmpty{})
	requireNoResourceDiags(t, diags)

	assert.Equal(t, map[string]string{"type": "gp3", "policy": ""}, stateVariables(t, set))
}

// On import (nothing in state) every variable on the template is read.
func TestFlattenClusterTemplateProfilesForState_ImportReadsAll(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)

	set, diags := flattenClusterTemplateProfilesForState(context.Background(), c, routes.ClusterConfigTemplateRecorderUID, recorderTemplate(t), types.SetNull(types.ObjectType{AttrTypes: clusterTemplateProfileAttrTypes}), explicitEmpty{})
	requireNoResourceDiags(t, diags)

	assert.Equal(t, map[string]string{"type": "gp3", "policy": "", "csi": "ext4"}, stateVariables(t, set))
}

// An empty value or empty cluster_ids is null, as the configuration does not set it, unless it was set empty.
func TestFlattenClusterTemplateProfilesForState_EmptyValues(t *testing.T) {
	ctx := context.Background()
	profiles := []*models.V1ClusterTemplateProfile{{UID: "p", Variables: []*models.V1ClusterTemplateVariable{
		{Name: "a", AssignStrategy: "all"},
		{Name: "b", AssignStrategy: "all"},
	}}}
	prior := templateProfileSet(t, map[string][]clusterTemplateVariableModel{"p": {
		{Name: types.StringValue("b"), Value: types.StringValue(""), AssignStrategy: types.StringValue("all"), ClusterIDs: types.SetValueMust(types.StringType, nil)},
	}})
	explicit := explicitEmpty{"cluster_profile.p.variables.b.value": true, "cluster_profile.p.variables.b.cluster_ids": true}

	set, diags := flattenClusterTemplateProfilesForState(ctx, nil, "t", profiles, types.SetNull(types.ObjectType{AttrTypes: clusterTemplateProfileAttrTypes}), explicit)
	requireNoResourceDiags(t, diags)
	got, _ := decodeSet[clusterTemplateProfileModel](ctx, set)
	vars, _ := decodeSet[clusterTemplateVariableModel](ctx, got[0].Variables)
	for _, v := range vars {
		assert.True(t, v.Value.IsNull(), v.Name.ValueString())
		assert.True(t, v.ClusterIDs.IsNull(), v.Name.ValueString())
	}

	// With "b" managed in state, only "b" is read, and its empty values are kept.
	set, diags = flattenClusterTemplateProfilesForState(ctx, nil, "t", profiles, prior, explicit)
	requireNoResourceDiags(t, diags)
	got, _ = decodeSet[clusterTemplateProfileModel](ctx, set)
	vars, _ = decodeSet[clusterTemplateVariableModel](ctx, got[0].Variables)
	require.Len(t, vars, 1)
	assert.Equal(t, "b", vars[0].Name.ValueString())
	assert.False(t, vars[0].Value.IsNull())
	assert.False(t, vars[0].ClusterIDs.IsNull())
}

func TestTemplateVariablesFromAPI(t *testing.T) {
	got := templateVariablesFromAPI([]*models.V1ClusterTemplateVariable{
		nil,
		{Name: "region", AssignStrategy: "cluster", Clusters: []*models.V1ClusterVariableValue{nil, {UID: "c2", Value: "x"}, {UID: "c1", Value: "x"}, {UID: ""}}},
		{Name: "plain", Value: "v"},
	})
	require.Len(t, got, 2)
	assert.Equal(t, templateVariable{Name: "region", Value: "x", AssignStrategy: "cluster", ClusterIDs: []string{"c1", "c2"}}, got[0])
	assert.Equal(t, "cluster", got[1].AssignStrategy, "the backend treats an empty strategy as cluster")
}

func TestToClusterTemplateProfiles(t *testing.T) {
	ctx := context.Background()
	none, diags := toClusterTemplateProfiles(ctx, types.SetNull(types.ObjectType{AttrTypes: clusterTemplateProfileAttrTypes}))
	requireNoResourceDiags(t, diags)
	assert.Nil(t, none)

	set := templateProfileSet(t, map[string][]clusterTemplateVariableModel{
		"p2": nil,
		"p1": {
			templateVarModel("b", "2", "all", "ignored"),
			templateVarModel("a", "1", "cluster", "c2", "c1"),
		},
	})
	got, diags := toClusterTemplateProfiles(ctx, set)
	requireNoResourceDiags(t, diags)
	require.Len(t, got, 2)
	assert.Equal(t, "p1", got[0].UID)
	assert.Equal(t, "p2", got[1].UID)
	assert.Empty(t, got[1].Variables)
	require.Len(t, got[0].Variables, 2)
	assert.Equal(t, "a", got[0].Variables[0].Name)
	require.Len(t, got[0].Variables[0].Clusters, 2)
	assert.Equal(t, "c1", got[0].Variables[0].Clusters[0].UID)
	assert.Equal(t, "1", got[0].Variables[0].Clusters[0].Value)
	assert.Empty(t, got[0].Variables[1].Clusters, "an `all` variable sends no clusters")
}

func TestCarryStoredTemplateVariables(t *testing.T) {
	ctx := context.Background()
	stored := templateProfileSet(t, map[string][]clusterTemplateVariableModel{
		"p1": {templateVarModel("a", "1", "all")},
		"p2": {templateVarModel("b", "2", "all")},
	})
	run := func(state, plan types.Set) types.Set {
		req := planmodifier.SetRequest{StateValue: state, PlanValue: plan}
		resp := &planmodifier.SetResponse{PlanValue: plan}
		carryStoredTemplateVariables{}.PlanModifySet(ctx, req, resp)
		requireNoResourceDiags(t, resp.Diagnostics)
		return resp.PlanValue
	}

	t.Run("a profile without variables keeps the stored ones", func(t *testing.T) {
		plan := templateProfileSet(t, map[string][]clusterTemplateVariableModel{
			"p1": nil,
			"p2": {templateVarModel("b", "changed", "all")},
			"p3": nil,
		})
		got, diags := decodeSet[clusterTemplateProfileModel](ctx, run(stored, plan))
		requireNoResourceDiags(t, diags)
		byID := map[string]int{}
		for _, p := range got {
			byID[p.ID.ValueString()] = len(p.Variables.Elements())
			if p.ID.ValueString() == "p2" {
				vars, _ := decodeSet[clusterTemplateVariableModel](ctx, p.Variables)
				assert.Equal(t, "changed", vars[0].Value.ValueString(), "configured variables are not replaced")
			}
		}
		assert.Equal(t, map[string]int{"p1": 1, "p2": 1, "p3": 0}, byID)
	})
	t.Run("nothing to carry leaves the plan alone", func(t *testing.T) {
		plan := templateProfileSet(t, map[string][]clusterTemplateVariableModel{"p9": nil})
		assert.True(t, plan.Equal(run(stored, plan)))
	})
	t.Run("a create, and an unknown plan, are left alone", func(t *testing.T) {
		plan := templateProfileSet(t, map[string][]clusterTemplateVariableModel{"p1": nil})
		null := types.SetNull(types.ObjectType{AttrTypes: clusterTemplateProfileAttrTypes})
		assert.True(t, plan.Equal(run(null, plan)))
		unknown := types.SetUnknown(types.ObjectType{AttrTypes: clusterTemplateProfileAttrTypes})
		assert.True(t, unknown.Equal(run(stored, unknown)))
	})
	t.Run("a profile of which the id is not known yet is left alone", func(t *testing.T) {
		plan, diags := modelSet(ctx, clusterTemplateProfileAttrTypes, []clusterTemplateProfileModel{{
			ID: types.StringUnknown(), Variables: types.SetValueMust(types.ObjectType{AttrTypes: clusterTemplateVariableAttrTypes}, nil),
		}})
		requireNoResourceDiags(t, diags)
		assert.True(t, plan.Equal(run(stored, plan)))
	})
	assert.NotEmpty(t, carryStoredTemplateVariables{}.Description(ctx))
	assert.NotEmpty(t, carryStoredTemplateVariables{}.MarkdownDescription(ctx))
}

// Changing only "cluster"-strategy values sends one PATCH per variable, the
// same call the UI makes, and no profiles PUT.
func TestUpdateClusterConfigTemplateProfiles_PatchPerVariable(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)
	routes.ResetClusterConfigTemplateCalls()

	pid := routes.ClusterConfigTemplateRecorderProfileUID
	oldSet := templateProfileSet(t, map[string][]clusterTemplateVariableModel{pid: {
		templateVarModel("type", "gp3", "cluster", "cid-1"),
		templateVarModel("policy", "Create", "cluster", "cid-1"),
	}})
	newSet := templateProfileSet(t, map[string][]clusterTemplateVariableModel{pid: {
		templateVarModel("type", "gp4", "cluster", "cid-1"),
		templateVarModel("policy", "Delete", "cluster", "cid-1"),
	}})
	require.NoError(t, updateClusterConfigTemplateProfiles(context.Background(), c, routes.ClusterConfigTemplateRecorderUID, oldSet, newSet))

	calls := routes.ClusterConfigTemplateCalls()
	require.Len(t, calls, 2)
	got := map[string]string{}
	for _, call := range calls {
		assert.Equal(t, "PATCH", call.Method)
		var body models.V1ClusterTemplateProfilesVariablesBatchEntity
		require.NoError(t, json.Unmarshal(call.Body, &body))
		require.Len(t, body.Profiles, 1)
		assert.Equal(t, pid, *body.Profiles[0].UID)
		require.Len(t, body.Profiles[0].Variables, 1)
		v := body.Profiles[0].Variables[0]
		require.Len(t, v.Clusters, 1)
		assert.Equal(t, "cid-1", v.Clusters[0].UID)
		got[*v.Name] = v.Clusters[0].Value
	}
	assert.Equal(t, map[string]string{"type": "gp4", "policy": "Delete"}, got)
}

// Adding a variable needs the profiles PUT; the PUT keeps the template's
// unmanaged "csi" variable, then the new variable's value is PATCHed.
func TestUpdateClusterConfigTemplateProfiles_PutKeepsUnmanagedVariables(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)
	routes.ResetClusterConfigTemplateCalls()

	pid := routes.ClusterConfigTemplateRecorderProfileUID
	oldSet := templateProfileSet(t, map[string][]clusterTemplateVariableModel{pid: {
		templateVarModel("type", "gp3", "cluster", "cid-1"),
	}})
	newSet := templateProfileSet(t, map[string][]clusterTemplateVariableModel{pid: {
		templateVarModel("type", "gp3", "cluster", "cid-1"),
		templateVarModel("policy", "Create", "cluster", "cid-1"),
	}})
	require.NoError(t, updateClusterConfigTemplateProfiles(context.Background(), c, routes.ClusterConfigTemplateRecorderUID, oldSet, newSet))

	calls := routes.ClusterConfigTemplateCalls()
	require.Len(t, calls, 2)
	assert.Equal(t, "PUT", calls[0].Method)
	assert.Equal(t, "PATCH", calls[1].Method)

	var put models.V1ClusterTemplateProfilesUpdateEntity
	require.NoError(t, json.Unmarshal(calls[0].Body, &put))
	require.Len(t, put.Profiles, 1)
	names := []string{}
	for _, v := range put.Profiles[0].Variables {
		names = append(names, v.Name)
	}
	assert.ElementsMatch(t, []string{"type", "policy", "csi"}, names)

	var patch models.V1ClusterTemplateProfilesVariablesBatchEntity
	require.NoError(t, json.Unmarshal(calls[1].Body, &patch))
	assert.Equal(t, "policy", *patch.Profiles[0].Variables[0].Name)
}

// No variable change sends nothing.
func TestUpdateClusterConfigTemplateProfiles_NoVariableChangeSendsNothing(t *testing.T) {
	c := castV1Client(t, unitTestMockAPIClient)
	routes.ResetClusterConfigTemplateCalls()

	set := templateProfileSet(t, map[string][]clusterTemplateVariableModel{routes.ClusterConfigTemplateRecorderProfileUID: {
		templateVarModel("type", "gp3", "cluster", "cid-1"),
	}})
	require.NoError(t, updateClusterConfigTemplateProfiles(context.Background(), c, routes.ClusterConfigTemplateRecorderUID, set, set))

	assert.Empty(t, routes.ClusterConfigTemplateCalls())
}

func TestTemplateProfilesFromModelValue(t *testing.T) {
	got, diags := templateProfilesFromSet(context.Background(), templateProfileSet(t, map[string][]clusterTemplateVariableModel{
		"p": {{Name: types.StringValue("v"), Value: types.StringNull(), AssignStrategy: types.StringValue(""), ClusterIDs: types.SetNull(types.StringType)}},
	}))
	requireNoResourceDiags(t, diags)
	assert.Equal(t, templateVariable{Name: "v", AssignStrategy: "all"}, got["p"]["v"])
}
