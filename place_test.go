package main

import "testing"

func TestPlaces(t *testing.T) {
	mk := func(id int, c string, cu int64, ti string) *Item {
		return &Item{ID: id, Name: "x.jpg", C: c, CU: cu, Title: ti, path: c}
	}
	a, b, c := mk(1, "2021-07-18T16:00:00", 1000000, "Camping"), mk(2, "2021-07-18T16:01:00", 1060000, "Camping"), mk(3, "2023-01-01T10:00:00", 9000000, "Ski")
	app.items, app.titles, app.places = []*Item{a, b, c}, map[string]string{}, map[string]placeRec{}
	defer func() { app.items = nil }()
	setPlaces([]placeAsk{{3, 1000001, a.C, "Camping"}})
	if s := byPlace(app.items); s[1] != c || c.Was != "Ski" || c.C != "2023-01-01T10:00:00" {
		t.Fatal("placement", s[1].ID, c.Was)
	}
	if n := numberTitles(app.items)[3]; n != "Camping 02.jpg" {
		t.Fatal(n)
	}
	if o := ownDates(app.items); len(o) != 2 {
		t.Fatal(len(o))
	}
	was := map[*Item]int64{a: a.CU}
	a.CU, a.C = 2000000, "2021-07-18T17:00:00"
	if !shiftPlaces(was) || c.Pos != 2000001 || c.PC != a.C {
		t.Fatal("voisin corrigé", c.Pos)
	}
	setPlaces([]placeAsk{{ID: 3, Title: c.Was}})
	if c.Pos != 0 || c.Title != "Ski" || len(app.places) != 0 {
		t.Fatal("retour", c.Pos, c.Title)
	}
}
