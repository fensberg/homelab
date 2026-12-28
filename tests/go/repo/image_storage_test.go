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

// The hypervisor's image storage takes images its API can import (#741), by
// the real tasks against a host whose `pvesh` and `pvesm` are stand-ins that
// answer as the case says and record what they were asked. Setting what a
// storage holds replaces the whole list, so what it held already has to be
// said again: one left out is one the host stops accepting.
func TestTheImageStorageTakesImagesToImport(t *testing.T) {
	heavy(t, "runs ansible-playbook")
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Fatal("ansible-playbook is not on PATH; take delivery of it: scripts/take-delivery.sh ansible-core")
	}
	const tasks = "management/hypervisor/tasks/image-storage.yml"
	included := false
	for _, task := range hypervisorPlay(t).Tasks {
		included = included || task.Is("import_tasks") && filepath.Join(filepath.Dir(hypervisorPlaybook), fmt.Sprint(task.Args["_raw"])) == tasks
	}
	if !included {
		t.Errorf("the hypervisor's playbook does not include %s, so no hypervisor is told", tasks)
	}
	for name, c := range map[string]struct {
		supplied string // the inventory's line, or none
		storage  string // what the host says of the storage
		asked    string // what pvesm was asked
		refused  string // what a refusal says, or nothing
	}{
		"it holds installer images only": {
			"machine_images: stand-in-images", `{"storage":"stand-in-images","type":"dir","content":"iso,vztmpl"}`,
			"set stand-in-images --content iso,vztmpl,import", "",
		},
		"it takes them already": {
			"machine_images: stand-in-images", `{"storage":"stand-in-images","type":"dir","content":"import,iso"}`, "", "",
		},
		"the host does not say what it holds": {
			"machine_images: stand-in-images", `{"storage":"stand-in-images","type":"dir"}`, "", "does not say it holds iso",
		},
		"the inventory names none": {"", `{}`, "", "was not supplied"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			path := fakeTools(t, map[string]string{
				"pvesh": "[ \"$*\" = 'get /storage/stand-in-images --output-format json' ] || exit 1\necho '" + c.storage + "'\n",
				"pvesm": "echo \"$*\" >>" + calls + "\n",
			})
			root := repository(t).CopyOf(t, tasks)
			root.Write(t, "hosts.yml", "all:\n  hosts:\n    stand-in:\n      ansible_connection: local\n"+
				"      ansible_python_interpreter: \"{{ ansible_playbook_python }}\"\n      "+c.supplied+"\n")
			root.Write(t, "play.yml", "- hosts: all\n  gather_facts: false\n  tasks:\n    - ansible.builtin.import_tasks: "+tasks+"\n")
			stdout, stderr, err := root.Invoke(parsed.Run{Env: []string{
				"PATH=" + path,
				"ANSIBLE_CONFIG=" + filepath.Join(dir, "none.cfg"),
				"ANSIBLE_LOCAL_TEMP=" + filepath.Join(dir, "tmp"),
				"ANSIBLE_REMOTE_TEMP=" + filepath.Join(dir, "tmp", "remote"),
				"ANSIBLE_NOCOLOR=1",
			}}, "ansible-playbook", "-i", "hosts.yml", "play.yml")
			out := strings.Join(strings.Fields(string(stdout)+string(stderr)), " ")
			body, _ := os.ReadFile(calls)
			if asked := strings.TrimSpace(string(body)); asked != c.asked {
				t.Errorf("the host was asked %q, want %q\n%s", asked, c.asked, out)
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
