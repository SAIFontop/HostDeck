package blueprint

import "testing"

func TestMerge(t *testing.T) {
	a, b, c := &Blueprint{ID: "a", Name: "A"}, &Blueprint{ID: "b", Name: "B"}, &Blueprint{ID: "c"}
	b2 := &Blueprint{ID: "b", Name: "B2"}
	got := Merge([]*Blueprint{a, b}, []*Blueprint{c, b2})
	if len(got) != 3 || got[0] != a || got[1] != b2 || got[2] != c {
		t.Fatalf("unexpected merge result: %+v", got)
	}
}
