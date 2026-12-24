package main

import (
	"os"
	"strings"
	"testing"
)

// A keyword of a group can have a table of its own too: an amount that lies in both counts once.
func TestAmountsCountOnce(t *testing.T) {
	db := bankDB()
	s := &source{ctx: t.Context(), c: testConfig(t, nil), q: fakeConn{db}}
	k := keyword{num: 778, name: "Betrag", datatype: 3, groups: []groupTable{{num: 31, keywords: map[int64]bool{778: false}}, {num: 32, multi: true, keywords: map[int64]bool{778: false}}}}
	if _, err := s.sums([]string{"i.itemtypenum = 185"}, nil, []keyword{k}); err != nil {
		t.Fatal(err)
	}
	q := db.asked[len(db.asked)-1]
	for _, want := range []string{"NOT EXISTS (SELECT 1 FROM hsi.keygroupdata31 kg WHERE kg.itemnum = own.itemnum AND kg.kg778 = own.val)", "AND NOT EXISTS (SELECT 1 FROM hsi.keyrecorddata32 kg", "FROM hsi.keyitem778"} {
		if !strings.Contains(q, want) {
			t.Errorf("%q not in %s", want, q)
		}
	}
	if strings.Count(q, "UNION ALL") != 2 {
		t.Error(q)
	}
	if f := os.Getenv("SQL_OUT"); f != "" {
		os.WriteFile(f, []byte(q), 0o600)
	}
	k.onlyGroups = true
	if _, err := s.sums(nil, nil, []keyword{k}); err != nil || strings.Contains(db.asked[len(db.asked)-1], "keyitem778") {
		t.Error("a table that is not there is read", err)
	}
}
