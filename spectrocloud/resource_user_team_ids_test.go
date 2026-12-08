package spectrocloud

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func uidSummaries(uids ...string) []*models.V1UIDSummary {
	out := make([]*models.V1UIDSummary, 0, len(uids))
	for _, u := range uids {
		out = append(out, &models.V1UIDSummary{UID: u})
	}
	return out
}

func TestFlattenUserTeamIDs(t *testing.T) {
	tests := []struct {
		name     string
		prior    []interface{}
		teams    []*models.V1UIDSummary
		expected []string
	}{
		{"no prior, no teams", nil, nil, nil},
		{"no prior, teams from spectrocloud_team", nil, uidSummaries("a", "b"), []string{"a", "b"}},
		{"prior kept, extra team ignored", []interface{}{"a"}, uidSummaries("b", "a"), []string{"a"}},
		{"prior order preserved", []interface{}{"b", "a"}, uidSummaries("a", "b"), []string{"b", "a"}},
		{"prior team removed outside terraform", []interface{}{"a", "b"}, uidSummaries("a"), []string{"a"}},
		{"all prior teams removed", []interface{}{"a"}, nil, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, flattenUserTeamIDs(tt.prior, tt.teams))
		})
	}
}

func userTeamIDsDiff(t *testing.T, stateTeams []interface{}, cfgTeams []interface{}) *terraform.InstanceDiff {
	r := resourceUser()
	base := map[string]interface{}{
		"first_name": "John",
		"last_name":  "Doe",
		"email":      "john@example.com",
	}
	stateCfg := map[string]interface{}{}
	for k, v := range base {
		stateCfg[k] = v
	}
	stateCfg["team_ids"] = stateTeams
	d := schema.TestResourceDataRaw(t, r.Schema, stateCfg)
	d.SetId("user-uid")
	state := d.State()

	newCfg := map[string]interface{}{}
	for k, v := range base {
		newCfg[k] = v
	}
	if cfgTeams != nil {
		newCfg["team_ids"] = cfgTeams
	}
	diff, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(newCfg), nil)
	require.NoError(t, err)
	return diff
}

// Membership managed only on spectrocloud_team: state holds the team read from
// Palette, config omits team_ids. Must plan clean, not replace the user.
func TestResourceUser_TeamIDsFromTeamResourcePlansClean(t *testing.T) {
	diff := userTeamIDsDiff(t, []interface{}{"team-uid"}, nil)
	if diff != nil {
		for k, a := range diff.Attributes {
			assert.Failf(t, "unexpected diff", "%s: %q -> %q (requiresNew=%v)", k, a.Old, a.New, a.RequiresNew)
		}
		assert.False(t, diff.RequiresNew())
	}
}

// Changing configured team_ids still forces a new user, as before.
func TestResourceUser_TeamIDsChangeStillForcesNew(t *testing.T) {
	diff := userTeamIDsDiff(t, []interface{}{"a"}, []interface{}{"b"})
	require.NotNil(t, diff)
	assert.True(t, diff.RequiresNew())
}
