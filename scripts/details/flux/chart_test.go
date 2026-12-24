package flux

import "testing"

type object = map[string]any

func source(kind, namespace, url string, ref object) object {
	return object{"kind": kind, "metadata": object{"name": "thing", "namespace": namespace}, "spec": object{"url": url, "ref": ref}}
}

func TestAReleaseSaysWhichChartItInstalls(t *testing.T) {
	listed := func(ref object) object {
		return object{"metadata": object{"namespace": "things"}, "spec": object{"chart": object{"spec": object{"chart": "a", "version": "1.0.0", "sourceRef": ref}}}}
	}
	taken := func(ref object) object {
		return object{"metadata": object{"namespace": "things"}, "spec": object{"chartRef": ref}}
	}
	docs := []object{
		source(HelmRepository, "elsewhere", "https://other.example.com", nil),
		source(HelmRepository, "things", "https://charts.example.com", nil),
		source(OCIRepository, "elsewhere", "oci://registry.example.com/other/thing", object{"tag": "9.0.0"}),
		source(OCIRepository, "things", "oci://registry.example.com/charts/thing", object{"tag": "2.0.0"}),
	}
	for name, c := range map[string]struct {
		release object
		want    Chart
	}{
		"listed in a repository":       {listed(object{"name": "thing"}), Chart{"a", "1.0.0", "https://charts.example.com"}},
		"listed in another namespace":  {listed(object{"name": "thing", "namespace": "elsewhere"}), Chart{"a", "1.0.0", "https://other.example.com"}},
		"listed somewhere not here":    {listed(object{"name": "gone"}), Chart{"a", "1.0.0", ""}},
		"taken from its own source":    {taken(object{"name": "thing"}), Chart{"thing", "2.0.0", "oci://registry.example.com/charts"}},
		"taken from another namespace": {taken(object{"name": "thing", "namespace": "elsewhere"}), Chart{"thing", "9.0.0", "oci://registry.example.com/other"}},
		"taken from one not here":      {taken(object{"name": "gone"}), Chart{"gone", "", ""}},
		"nothing at all":               {object{}, Chart{}},
	} {
		if got := ChartOf(c.release, docs); got != c.want {
			t.Errorf("%s: read as %+v, want %+v", name, got, c.want)
		}
		if got := ChartName(c.release); got != c.want.Name {
			t.Errorf("%s: named %q, want %q", name, got, c.want.Name)
		}
	}
}
