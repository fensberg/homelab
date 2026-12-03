package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"homelab/contractor/config"
	"homelab/details/capacity"
)

// machinesLeft is a site's workers as a change leaves them: the record's,
// less the ones the change's pools take away, and each one it resizes at its
// new size. Cluster Autoscaler asks the same before it removes a node: would
// what runs on it fit on the rest. Here it is asked of the change, before it
// merges, with each worker the change leaves gone in turn as well, since the
// roll takes them down one at a time.
type machinesLeft struct {
	after   capacity.Snapshot
	removed []string
	changed bool
}

// unchanged is a site whose change leaves its machines as they are.
func unchanged(s capacity.Snapshot) machinesLeft { return machinesLeft{after: s} }

// leftBy is the workers a change leaves: the pools of the tree it is a change
// from against its own, read from each tree's config template.
func leftBy(s capacity.Snapshot, beforeTemplate, nowTemplate, site string) (machinesLeft, error) {
	was, err := poolsIn(beforeTemplate, site)
	if err != nil {
		return machinesLeft{}, fmt.Errorf("the site's workers before the change: %w", err)
	}
	is, err := poolsIn(nowTemplate, site)
	if err != nil {
		return machinesLeft{}, fmt.Errorf("the site's workers with the change: %w", err)
	}
	wasAt, isAt := byKey(was), byKey(is)
	out := machinesLeft{}
	for _, o := range s.Objects {
		if o["kind"] != "Node" {
			out.after.Objects = append(out.after.Objects, o)
			continue
		}
		name := fmt.Sprint(dict(o["metadata"])["name"])
		key := name[strings.LastIndex(name, "-")+1:]
		before, inBefore := wasAt[key]
		now, inNow := isAt[key]
		switch {
		case inBefore && !inNow:
			out.removed = append(out.removed, name)
			out.changed = true
			out.after.Objects = append(out.after.Objects, o)
		case inBefore && inNow && (before.MemoryMiB != now.MemoryMiB || before.Cores != now.Cores):
			resized, err := resizedBy(o, int64(now.MemoryMiB-before.MemoryMiB)<<20, int64(now.Cores-before.Cores)*1000)
			if err != nil {
				return machinesLeft{}, fmt.Errorf("%s: %w", name, err)
			}
			out.after.Objects = append(out.after.Objects, resized)
			out.changed = true
		default:
			out.after.Objects = append(out.after.Objects, o)
		}
	}
	out.after.Taken = s.Taken
	sort.Strings(out.removed)
	return out, nil
}

// poolsIn is a tree's pools for the site. A tree with no config template
// declares none: it changes no worker, which is what a tree that holds only
// a site's work is.
func poolsIn(template, site string) (map[string]config.WorkerPool, error) {
	if _, err := os.Stat(template); errors.Is(err, fs.ErrNotExist) {
		return map[string]config.WorkerPool{}, nil
	}
	return config.WorkerPoolsOf(template, site)
}

// remaining is the workers the change leaves running, by name.
func (m machinesLeft) remaining() []string {
	gone := map[string]bool{}
	for _, r := range m.removed {
		gone[r] = true
	}
	var out []string
	for _, w := range m.after.Workers() {
		if !gone[w] {
			out = append(out, w)
		}
	}
	return out
}

// byKey is each worker a site's pools declare, by its key: the last number
// of its address.
func byKey(pools map[string]config.WorkerPool) map[string]config.WorkerPool {
	out := map[string]config.WorkerPool{}
	for _, p := range pools {
		for i := range max(p.Count, 0) {
			out[strconv.Itoa(p.First+i)] = p
		}
	}
	return out
}

// resizedBy is a node with what it holds for pods moved by the change in
// its size: its memory by bytes and its processors by thousandths. What the
// machine keeps for itself does not move with its size.
func resizedBy(node capacity.Object, bytes, milli int64) (capacity.Object, error) {
	raw, err := json.Marshal(node)
	if err != nil {
		return nil, err
	}
	var out capacity.Object
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	for _, field := range []string{"allocatable", "capacity"} {
		held := dict(dict(out["status"])[field])
		if len(held) == 0 {
			continue
		}
		mem, err := capacity.Bytes(fmt.Sprint(held["memory"]))
		if err != nil {
			return nil, err
		}
		if mem+bytes <= 0 {
			return nil, fmt.Errorf("a change that leaves it no memory for pods")
		}
		held["memory"] = strconv.FormatInt((mem+bytes)>>10, 10) + "Ki"
		cpu, err := millicores(fmt.Sprint(held["cpu"]))
		if err != nil {
			return nil, err
		}
		if cpu+milli <= 0 {
			return nil, fmt.Errorf("a change that leaves it no processor for pods")
		}
		held["cpu"] = strconv.FormatInt(cpu+milli, 10) + "m"
	}
	return out, nil
}

// millicores is a processor amount as Kubernetes writes one, in thousandths.
func millicores(written string) (int64, error) {
	if n, ok := strings.CutSuffix(written, "m"); ok {
		v, err := strconv.ParseInt(n, 10, 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("%q is not an amount of processor", written)
		}
		return v, nil
	}
	v, err := strconv.ParseFloat(written, 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("%q is not an amount of processor", written)
	}
	return int64(math.Round(v * 1000)), nil
}
