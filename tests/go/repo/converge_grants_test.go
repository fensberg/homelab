package repo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const convergeGrants = "management/hypervisor/tasks/converge-grants.yml"

// accessList is a stand-in for the hypervisor's own: `pveum acl` as the host
// keeps it, in a file, so a test reads what a run leaves and not what it asked.
// A path keeps one entry for each holder and role, as Proxmox does. broken is
// what the host accepts and does not do.
func accessList(file, broken string) string {
	return `store="` + file + `"
case "$1 $2" in
"role list") echo '[{"roleid":"ConvergeNode"}]'; exit 0 ;;
"acl list") cat "$store"; exit 0 ;;
"acl ` + broken + `") exit 0 ;;
esac
[ "$1" = acl ] || exit 0
what=$2 path=$3; shift 3; propagate=1 holders=
while [ $# -gt 0 ]; do
	case "$1" in
	--roles) role=$2 ;;
	--propagate) propagate=$2 ;;
	--users | --tokens) holders="$holders $2" ;;
	esac
	shift 2
done
for who in $holders; do
	kept=$(jq -c --arg p "$path" --arg r "$role" --arg w "$who" 'map(select(.path != $p or .roleid != $r or .ugid != $w))' "$store")
	[ "$what" = delete ] || kept=$(jq -c --arg p "$path" --arg r "$role" --arg w "$who" --argjson on "$propagate" '. + [{path: $p, roleid: $r, ugid: $w, propagate: $on}]' <<<"$kept")
	echo "$kept" >"$store"
done
`
}

type grant struct {
	Path      string `json:"path"`
	Role      string `json:"roleid"`
	Holder    string `json:"ugid"`
	Propagate int    `json:"propagate"`
}

// The converge's token reaches what the site owns on its hypervisor, and two
// things to read beside it; whatever else it held is taken away, whoever
// granted it, and a host that keeps one is refused (#923).
func TestTheConvergesTokenReachesOnlyWhatTheSiteOwns(t *testing.T) {
	heavy(t, "runs ansible-playbook")
	owns := []string{
		"/ ConvergeReadsHost 0",
		"/nodes/stand-in ConvergeNode 1",
		"/pool/north-control-plane Machines 1",
		"/pool/north-templates Machines 1",
		"/pool/north-untrusted Machines 1",
		"/pool/north-workers Machines 1",
		"/sdn/zones/zone7 ConvergeNetwork 1",
		"/storage/tank ConvergeDisks 1",
		"/vms ConvergeReadsMachines 1",
	}
	images := `{"path":"/storage/site7-images","roleid":"Images","ugid":"u@r","propagate":1}`
	for name, c := range map[string]struct {
		before  string // what the host grants when the run starts
		unset   string // the one name that was not supplied
		broken  string // what the host accepts and does not do
		others  int    // grants that are nobody's of the converge
		keeps   bool   // the images' storage, which another file grants
		refused string
	}{
		"a host that granted nothing": {before: "[]"},
		"one that granted everything at the root": {
			before: `[{"path":"/","roleid":"Machines","ugid":"u@r","propagate":1},{"path":"/","roleid":"Machines","ugid":"u@r!t","propagate":1},` + images + `]`, keeps: true},
		"a grant somebody added by hand": {
			before: `[{"path":"/storage/local","roleid":"ConvergeDisks","ugid":"u@r!t","propagate":1},{"path":"/vms","roleid":"Administrator","ugid":"u@r","propagate":1}]`},
		"another token of the same user": {
			before: `[{"path":"/","roleid":"Administrator","ugid":"u@r!another","propagate":1}]`},
		"somebody else's grants": {
			before: `[{"path":"/","roleid":"Machines","ugid":"u@realm","propagate":1},{"path":"/","roleid":"Machines","ugid":"au@r","propagate":1}]`, others: 2},
		"the host's settings with all beneath them": {
			before: `[{"path":"/","roleid":"ConvergeReadsHost","ugid":"u@r!t","propagate":1}]`},
		"a host that keeps what is taken away": {
			before: `[{"path":"/","roleid":"Machines","ugid":"u@r!t","propagate":1}]`, broken: "delete", refused: "u@r!t is granted something"},
		"a host that does not grant": {before: "[]", broken: "modify", refused: "lacks something it does"},
		"no pool of control planes":  {before: "[]", unset: "control_plane_pool", refused: "not supplied"},
		"no pool of workers":         {before: "[]", unset: "worker_pool", refused: "not supplied"},
		"no pool of untrusted":       {before: "[]", unset: "untrusted_pool", refused: "not supplied"},
		"no pool of templates":       {before: "[]", unset: "template_pool", refused: "not supplied"},
		"no storage of images":       {before: "[]", unset: "image_storage", refused: "not supplied"},
		"no storage of disks":        {before: "[]", unset: "machine_disks", refused: "not supplied"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "acl")
			if err := os.WriteFile(file, []byte(c.before), 0o600); err != nil {
				t.Fatal(err)
			}
			vars := map[string]string{"pve_user": "u", "pve_realm": "r", "pve_token_id": "t", "pve_role": "Machines", "image_role": "Images",
				"control_plane_pool": "north-control-plane", "worker_pool": "north-workers", "untrusted_pool": "north-untrusted", "template_pool": "north-templates",
				"image_storage": "site7-images", "machine_disks": "tank", "sdn_zone": "zone7"}
			if c.unset != "" {
				// The playbook's own word for a name nobody supplied; the
				// datastore is the inventory's, and has none.
				vars[c.unset] = map[bool]string{true: "", false: "UNSET"}[c.unset == "machine_disks"]
			}
			asked, out, err := runHypervisorTasks(t, convergeGrants, vars, map[string]string{"pveum": accessList(file, c.broken)})
			if c.refused != "" {
				if err == nil || !strings.Contains(out, c.refused) {
					t.Errorf("the tasks did not refuse saying %q: %v\n%s", c.refused, err, out)
				}
				if c.unset != "" && len(asked) != 0 {
					t.Errorf("the host was changed without a name it needs: %v", asked)
				}
				return
			}
			if err != nil {
				t.Fatalf("the tasks failed: %v\n%s", err, out)
			}
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var left []grant
			if err := json.Unmarshal(body, &left); err != nil {
				t.Fatalf("%v\n%s", err, body)
			}
			held, others := map[string][]string{}, 0
			for _, g := range left {
				if g.Holder != "u@r" && !strings.HasPrefix(g.Holder, "u@r!") {
					others++
					continue
				}
				held[g.Holder] = append(held[g.Holder], fmt.Sprintf("%s %s %d", g.Path, g.Role, g.Propagate))
			}
			if others != c.others {
				t.Errorf("%d grants of somebody else are left, want %d", others, c.others)
			}
			for _, who := range []string{"u@r", "u@r!t"} {
				want := slices.Clone(owns)
				if c.keeps && who == "u@r" {
					want = append(want, "/storage/site7-images Images 1")
				}
				slices.Sort(want)
				slices.Sort(held[who])
				if !slices.Equal(held[who], want) {
					t.Errorf("%s holds\n%s\nwant\n%s", who, strings.Join(held[who], "\n"), strings.Join(want, "\n"))
				}
				delete(held, who)
			}
			if len(held) != 0 {
				t.Errorf("another token of the user still holds something: %v", held)
			}
			// What each role may do. The two that reach beyond the site read.
			for _, role := range []string{
				"add ConvergeDisks --privs Datastore.AllocateSpace,Datastore.Audit",
				"add ConvergeNetwork --privs SDN.Use",
				"modify ConvergeNode --privs Sys.AccessNetwork,Sys.Audit",
				"add ConvergeReadsHost --privs Sys.Audit",
				"add ConvergeReadsMachines --privs VM.Audit",
			} {
				if !slices.Contains(asked, "pveum role "+role) {
					t.Errorf("the host was not asked to %s a role:\n%s", role, strings.Join(asked, "\n"))
				}
			}
		})
	}
}

// The role granted on the site's pools is over machines and pools alone, and
// the playbook grants the converge's user nothing outside the two files that
// say what it may reach: a grant beside them would be taken away by the next
// run, or by nobody.
func TestNothingElseGrantsTheConvergesToken(t *testing.T) {
	light(t)
	play := hypervisorPlay(t)
	privileges, _ := play.Vars["pve_role_privs"].([]any)
	if len(privileges) == 0 {
		t.Fatalf("%s gives the converge's role no privilege, so this read nothing", hypervisorPlaybook)
	}
	for _, p := range privileges {
		if name := fmt.Sprint(p); !strings.HasPrefix(name, "VM.") && !strings.HasPrefix(name, "Pool.") {
			t.Errorf("the role granted on the site's pools holds %s, which is over neither a machine nor a pool", name)
		}
	}
	seen := 0
	for _, task := range play.Tasks {
		words := fmt.Sprint(task.Args)
		if !strings.Contains(words, "acl modify") {
			continue
		}
		seen++
		if strings.Contains(words, "pve_user") {
			t.Errorf("%q grants the converge's user something outside %s", task.Name, convergeGrants)
		}
	}
	if seen == 0 {
		t.Errorf("no task of %s grants anything, so this looked at nothing", hypervisorPlaybook)
	}
}
