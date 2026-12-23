package tests

import (
	"errors"
	"strings"
	"testing"

	"webtyp.com/appkit/browser"
)

func menuIDs(t *testing.T, menu []browser.MenuGroup, offMenu ...string) (string, error) {
	t.Helper()
	app, b := browserKit(browser.Module{Name: "a", Screens: screensOf("a1", "a2")}, browser.Module{Name: "b", Screens: screensOf("b1")})
	b.Menu = menu
	b.OffMenu = offMenu
	s, err := newSession(app, b)
	if err != nil {
		return "", err
	}
	var out []string
	for _, g := range s.Screens {
		out = append(out, g.ID+":")
		for _, c := range g.Children {
			out = append(out, c.ID)
		}
	}
	return strings.Join(out, " "), nil
}

func TestMenu_OrderIsTheOrderWritten(t *testing.T) {
	got, err := menuIDs(t, []browser.MenuGroup{
		{ID: "g1", Screens: []string{"b1", "a2"}},
		{ID: "g2", Screens: []string{"a1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "g1: b1 a2 g2: a1" {
		t.Fatalf("menu must follow the written order, got %q", got)
	}
}

func TestMenu_WrongMenuStopsTheApp(t *testing.T) {
	cases := []struct {
		name string
		menu []browser.MenuGroup
		want error
	}{
		{"unknown screen", []browser.MenuGroup{{ID: "g", Screens: []string{"a1", "a2", "b1", "zz"}}}, browser.ErrMenuUnknownScreen},
		{"repeated screen", []browser.MenuGroup{{ID: "g", Screens: []string{"a1", "a2", "b1", "a1"}}}, browser.ErrMenuRepeatedScreen},
		{"hidden screen", []browser.MenuGroup{{ID: "g", Screens: []string{"a1", "b1"}}}, browser.ErrMenuScreenMissing},
		{"empty group", []browser.MenuGroup{{ID: "g"}}, browser.ErrMenuEmptyGroup},
	}
	for _, c := range cases {
		if _, err := menuIDs(t, c.menu); !errors.Is(err, c.want) {
			t.Errorf("%s: want %v, got %v", c.name, c.want, err)
		}
	}
}

// A screen the app lists in OffMenu exists (its form still opens from other screens) but is not drawn in the menu
// (ARCHITECTURE D98).
func TestMenu_OffMenuScreenIsLeftOut(t *testing.T) {
	got, err := menuIDs(t, []browser.MenuGroup{{ID: "g", Screens: []string{"a1", "b1"}}}, "a2")
	if err != nil {
		t.Fatal(err)
	}
	if got != "g: a1 b1" {
		t.Fatalf("a2 is off the menu, got %q", got)
	}
}

// OffMenu fails as loudly as Menu: an unknown screen, a screen also in a group, or OffMenu without Menu.
func TestMenu_WrongOffMenuStopsTheApp(t *testing.T) {
	all := []browser.MenuGroup{{ID: "g", Screens: []string{"a1", "a2", "b1"}}}
	if _, err := menuIDs(t, all, "zz"); !errors.Is(err, browser.ErrMenuUnknownScreen) {
		t.Errorf("unknown off-menu screen: want ErrMenuUnknownScreen, got %v", err)
	}
	if _, err := menuIDs(t, all, "a2"); !errors.Is(err, browser.ErrMenuRepeatedScreen) {
		t.Errorf("screen in a group and off the menu: want ErrMenuRepeatedScreen, got %v", err)
	}
	if _, err := menuIDs(t, nil, "a2"); !errors.Is(err, browser.ErrOffMenuWithoutMenu) {
		t.Errorf("OffMenu without Menu: want ErrOffMenuWithoutMenu, got %v", err)
	}
}
