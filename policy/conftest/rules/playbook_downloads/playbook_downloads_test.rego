package rules.playbook_downloads_test

import data.rules.playbook_downloads
import rego.v1

says(refusals, part) if {
	some msg in refusals
	contains(msg, part)
}

play(tasks) := [{"path": "management/play.yml", "contents": {"hosts": "all", "tasks": tasks}}]

task(module, args) := {"name": "Do it", module: args}

test_a_file_fetched_over_https_is_accepted if {
	count(playbook_downloads.deny) == 0 with input as play([task("ansible.builtin.get_url", {"url": "https://example.org/x", "validate_certs": true})])
}

test_plain_http_is_refused_for_each_that_fetches if {
	every module in ["ansible.builtin.get_url", "ansible.builtin.uri", "ansible.legacy.uri", "uri"] {
		refused := playbook_downloads.deny with input as play([task(module, {"url": "HTTP://example.org/x"})])
		count(refused) == 1
		says(refused, "asks HTTP://example.org/x over plain HTTP")
	}
}

test_each_check_turned_off_is_refused_by_its_setting if {
	every case in [
		{"module": "apt", "setting": "allow_unauthenticated", "off": true},
		{"module": "apt", "setting": "force", "off": true},
		{"module": "dnf", "setting": "disable_gpg_check", "off": true},
		{"module": "dnf", "setting": "sslverify", "off": false},
		{"module": "dnf", "setting": "validate_certs", "off": false},
		{"module": "get_url", "setting": "validate_certs", "off": false},
		{"module": "uri", "setting": "validate_certs", "off": false},
		{"module": "yum", "setting": "disable_gpg_check", "off": true},
		{"module": "yum", "setting": "sslverify", "off": false},
		{"module": "yum", "setting": "validate_certs", "off": false},
	] {
		refused := playbook_downloads.deny with input as play([task($"ansible.builtin.{case.module}", {case.setting: case.off})])
		count(refused) == 1
		says(refused, $"management/play.yml: {case.module} sets {case.setting}: {case.off}")
	}
}

test_yes_and_no_are_read_as_ansible_reads_them if {
	every off in ["no", "False", "0", "off"] {
		refused := playbook_downloads.deny with input as play([task("ansible.builtin.uri", {"validate_certs": off})])
		says(refused, "nothing knows who answered")
	}
	every on in ["yes", "True", "1", "on"] {
		refused := playbook_downloads.deny with input as play([task("ansible.builtin.apt", {"force": on})])
		says(refused, "nothing knows who made the package")
	}
}

test_a_setting_left_on_is_accepted if {
	count(playbook_downloads.deny) == 0 with input as play([task("ansible.builtin.apt", {"force": "no", "allow_unauthenticated": false})])
}

test_a_task_in_a_block_and_a_plays_defaults_are_read_too if {
	bad := {"validate_certs": false}
	refused := playbook_downloads.deny with input as play([{"block": [task("ansible.builtin.uri", bad)]}])
	count(refused) == 1
	by_default := playbook_downloads.deny with input as [{"path": "p.yml", "contents": {"hosts": "all", "module_defaults": {"ansible.builtin.uri": bad}}}]
	count(by_default) == 1
}

test_reading_nothing_is_refused if {
	every none in [[], play([task("ansible.builtin.debug", {"msg": "x"})]), [{"path": "w.json", "contents": {"uri": {"url": "http://x"}}}]] {
		playbook_downloads.deny == {"no playbook was read that fetches or installs anything, so none was checked for how"} with input as none
	}
}
