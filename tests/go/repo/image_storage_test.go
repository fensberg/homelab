package repo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// runHypervisorTasks runs one of the hypervisor playbook's task files whole,
// on a host whose programs are stand-ins, and returns what each was asked, in
// order, and what Ansible said. It fails when the playbook does not include
// the file: tasks nothing runs reach no hypervisor.
func runHypervisorTasks(t *testing.T, tasks string, vars, tools map[string]string) (asked []string, out string, err error) {
	t.Helper()
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Fatal("ansible-playbook is not on PATH; take delivery of it: scripts/take-delivery.sh ansible-core")
	}
	included := false
	for _, task := range hypervisorPlay(t).Tasks {
		included = included || task.Is("import_tasks") && filepath.Join(filepath.Dir(hypervisorPlaybook), fmt.Sprint(task.Args["_raw"])) == tasks
	}
	if !included {
		t.Errorf("the hypervisor's playbook does not include %s, so no hypervisor runs it", tasks)
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	stands := map[string]string{}
	for name, body := range tools {
		stands[name] = "echo \"" + name + " $*\" >>" + calls + "\n" + body
	}
	path := fakeTools(t, stands)
	root := repository(t).CopyOf(t, tasks)
	inventory := "all:\n  hosts:\n    stand-in:\n      ansible_connection: local\n" +
		"      ansible_python_interpreter: \"{{ ansible_playbook_python }}\"\n"
	for name, value := range vars {
		inventory += fmt.Sprintf("      %s: %q\n", name, value)
	}
	root.Write(t, "hosts.yml", inventory)
	root.Write(t, "play.yml", "- hosts: all\n  gather_facts: false\n  tasks:\n    - ansible.builtin.import_tasks: "+tasks+"\n")
	stdout, stderr, err := root.Invoke(parsed.Run{Env: []string{
		"PATH=" + path,
		"ANSIBLE_CONFIG=" + filepath.Join(dir, "none.cfg"),
		"ANSIBLE_LOCAL_TEMP=" + filepath.Join(dir, "tmp"),
		"ANSIBLE_REMOTE_TEMP=" + filepath.Join(dir, "tmp", "remote"),
		"ANSIBLE_NOCOLOR=1",
	}}, "ansible-playbook", "-i", "hosts.yml", "play.yml")
	body, _ := os.ReadFile(calls)
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		// What only reads is left out: what is asserted is what is changed.
		if line != "" && !strings.Contains(line, " get ") && !strings.Contains(line, " list ") {
			asked = append(asked, line)
		}
	}
	return asked, strings.Join(strings.Fields(string(stdout)+string(stderr)), " "), err
}

// The site gets a storage of its own that takes images its hypervisor's API
// can import (#741), beneath the one the host keeps images in, and the
// converge's token the right to delete there and nowhere else. The host's own
// storage is left as it is.
func TestTheImageStorageTakesImagesToImport(t *testing.T) {
	heavy(t, "runs ansible-playbook")
	const (
		shared  = `{"storage":"stand-in","type":"dir","path":"/kept/here","content":"iso,vztmpl"}`
		made    = `{"storage":"site7-images","type":"dir","path":"/kept/here/site7-images","content":"import"}`
		adds    = "pvesm add dir site7-images --path /kept/here/site7-images --content import"
		role    = "pveum role add Images --privs One,Two"
		grants  = "pveum acl modify /storage/site7-images --roles Images --users u@r --tokens u@r!t"
		noRoles = `[{"roleid":"Other"}]`
	)
	names := map[string]string{"machine_images": "stand-in", "image_storage": "site7-images"}
	for name, c := range map[string]struct {
		names          map[string]string
		storages, role string
		asked          []string
		refused        string
	}{
		"a host with none yet": {names, "[" + shared + "]", noRoles, []string{adds, role, grants}, ""},
		"it has one already": {names, "[" + shared + "," + made + "]", `[{"roleid":"Images"}]`,
			[]string{"pveum role modify Images --privs One,Two", grants}, ""},
		"the host does not say what its own holds": {names, `[{"storage":"stand-in","type":"dir","path":"/kept/here"}]`, noRoles, nil, "is a directory that holds iso"},
		"its own is no directory":                  {names, `[{"storage":"stand-in","type":"zfspool","content":"iso"}]`, noRoles, nil, "is a directory that holds iso"},
		"the host does not know it":                {names, "[" + made + "]", noRoles, nil, "is a directory that holds iso"},
		"the site's name was not supplied":         {map[string]string{"machine_images": "stand-in", "image_storage": "UNSET"}, "[]", noRoles, nil, "not supplied"},
		"the host's name was not supplied":         {map[string]string{"image_storage": "site7-images"}, "[]", noRoles, nil, "not supplied"},
	} {
		t.Run(name, func(t *testing.T) {
			vars := map[string]string{"image_role": "Images", "image_privs": "One,Two", "pve_user": "u", "pve_realm": "r", "pve_token_id": "t"}
			for k, v := range c.names {
				vars[k] = v
			}
			asked, out, err := runHypervisorTasks(t, "management/hypervisor/tasks/image-storage.yml", vars, map[string]string{
				"pvesh": "echo '" + c.storages + "'\n",
				"pveum": "[ \"$2\" = list ] && echo '" + c.role + "'\nexit 0\n",
				"pvesm": "",
			})
			if strings.Join(asked, "\n") != strings.Join(c.asked, "\n") {
				t.Errorf("the host was asked\n%s\nwant\n%s\n%s", strings.Join(asked, "\n"), strings.Join(c.asked, "\n"), out)
			}
			if c.refused == "" && err != nil {
				t.Errorf("the tasks failed: %v\n%s", err, out)
			}
			if c.refused != "" && (err == nil || !strings.Contains(out, c.refused)) {
				t.Errorf("the tasks did not refuse saying %q: %v\n%s", c.refused, err, out)
			}
		})
	}
}
