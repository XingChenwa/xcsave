package astro

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func first(group string) string {
	for _, g := range cat.Groups {
		if g.Name == group {
			return g.Records[0]
		}
	}
	panic(group)
}
func raven() string {
	for _, g := range cat.Groups {
		if g.Name == "TrophyItem" {
			for _, r := range g.Records {
				if strings.HasPrefix(r, "GodOfWarRaven") {
					return r
				}
			}
		}
	}
	panic("raven")
}
func profile(root string) string {
	return fmt.Sprintf("<%s>\r\n\t<Common>\r\n\t\t<NumCoin> 123 \t</NumCoin>\r\n\t</Common>\r\n\t<Progress/>\r\n\t<Level><first><IsCleared>false</IsCleared></first></Level>\r\n\t<Bot><%s><IsRescued>false</IsRescued></%s></Bot>\r\n\t<Blueprint/>\r\n\t<TrophyItem><%s><IsGot>true</IsGot></%s></TrophyItem>\r\n\t<UdsWorkaround/>\r\n\t<Opaque>unchanged text</Opaque>\r\n</%s>", root, first("Bot"), first("Bot"), raven(), raven(), root)
}
func fixture(multi bool) []byte {
	b := make([]byte, Size)
	put := func(o int, s string) { copy(b[o:], s); copy(b[o+len(s):], []byte{0, 0x8e, 3}) }
	put(0, profile("User1"))
	put(commonOffset, "<Common><Common><PlayingSaveSlot>1</PlayingSaveSlot><PlayCount>8</PlayCount></Common></Common>")
	if multi {
		put(0xc0000, profile("User2"))
		put(0x120000, profile("User3"))
	}
	b[Size-5] = 0xa7
	return b
}
func TestBulkCollectionPreservesOtherSectionsAndReferenceBytes(t *testing.T) {
	b := fixture(false)
	d, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	draft, e := d.Plan(map[string]editorhost.Mutation{}, "bulk:User1:collectBundle:User1.overview", editorhost.Mutation{"collectBundle", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	out, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	a := out.(*document)
	if a.source.Values["User1/Common/NumCoin"] != "99999" || !bytes.Equal(b[commonOffset:], a.source.Raw[commonOffset:]) || !bytes.Equal(b, d.source.Raw) {
		t.Fatal("scope or original changed")
	}
	if a.source.Values["User1/Blueprint/"+first("Blueprint")+"/IsGot"] != "true" || a.source.Values["User1/Opaque"] != "unchanged text" {
		t.Fatal("catalog fill or opaque text lost")
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), b, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), a.Bytes(), 0600)
	}
}
func TestAdditionalProfilesAndAbsoluteTextOffsets(t *testing.T) {
	b := fixture(true)
	d, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	if len(d.Categories()) != 22 || d.source.Values["Common/Common/PlayCount"] != "8" || d.source.Values["User2/Common/NumCoin"] != "123" {
		t.Fatal(d.Categories(), d.source.Values)
	}
	draft, e := d.Plan(map[string]editorhost.Mutation{}, id("User2/Common/NumCoin"), editorhost.Mutation{"edit", map[string]any{"value": 4567.0}})
	if e != nil {
		t.Fatal(e)
	}
	a, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	raw := a.Bytes()
	if !bytes.Equal(raw[:0xc0000], b[:0xc0000]) || !bytes.Equal(raw[0x120000:], b[0x120000:]) || a.(*document).source.Values["User2/Common/NumCoin"] != "4567" {
		t.Fatal("wrong profile modified")
	}
}
func TestRecordEditsResetAndKnownCatalogOnly(t *testing.T) {
	d, _ := Parse(fixture(false))
	path := "User1/Bot/" + first("Bot") + "/IsRescued"
	draft, e := d.Plan(map[string]editorhost.Mutation{}, id(parent(path)), editorhost.Mutation{"editRecord", map[string]any{"v0": true}})
	if e != nil {
		t.Fatal(e)
	}
	current, e := d.Updated(draft)
	if e != nil || current.(*document).source.Values[path] != "true" {
		t.Fatal(e)
	}
	draft, e = d.Plan(draft, "bulk:User1:ravens:User1.trophy", editorhost.Mutation{"ravens", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	current, e = d.Updated(draft)
	if e != nil || current.(*document).source.Values["User1/TrophyItem/"+raven()+"/IsGot"] != "false" || current.(*document).source.Values[path] != "true" {
		t.Fatal(e)
	}
	for _, p := range []string{"add:User1/Bot/unknown/IsRescued", id("Common/Common/PlayCount"), id("User1/Level/first/IsCleared")} {
		if _, e = d.Plan(map[string]editorhost.Mutation{}, p, editorhost.Mutation{"edit", map[string]any{"value": true}}); e == nil {
			t.Fatal(p)
		}
	}
	if _, e = d.Plan(map[string]editorhost.Mutation{}, id(path), editorhost.Mutation{"edit", map[string]any{"value": "true"}}); e == nil {
		t.Fatal("string accepted as boolean")
	}
}
func TestMalformedTreesAndCapacity(t *testing.T) {
	for _, xml := range []string{"<User1><Common><NumCoin>1</NumCoin></Common><Progress/><Level/></User2>", "<User1><Common><NumCoin>1</NumCoin><NumCoin>2</NumCoin></Common><Progress/><Level/></User1>", "<User1><Common><NumCoin>1</NumCoin></Common><Progress/><Level/><x><y>bad<x></y></x></User1>"} {
		b := fixture(false)
		clear(b[:commonOffset])
		copy(b, xml)
		if _, e := Parse(b); e == nil {
			t.Fatal(xml)
		}
	}
	b := fixture(false)
	copy(b[4096:], profile("User2"))
	copy(b[8192:], profile("User2"))
	if _, e := Parse(b); e == nil {
		t.Fatal("duplicate profile")
	}
	d, _ := Parse(fixture(false))
	d.source.Sections[0].Limit = d.source.Sections[0].End + len(d.source.Sections[0].Residue)
	if _, e := d.source.encode([]edit{{"User1/Blueprint/" + first("Blueprint") + "/IsGot", "true"}}); e == nil {
		t.Fatal("capacity overflow accepted")
	}
}
func TestWorkspaceDynamicCategoryUndoAndSave(t *testing.T) {
	s := Spec()
	c, file := hosttest.Setup(t, s, fixture(true))
	h := editorhost.New(s, c, "secret")
	catalog := hosttest.Call(t, h, "/xcsave/editor", nil, 200)
	if len(catalog["categories"].([]any)) != 22 {
		t.Fatal(catalog)
	}
	rev := catalog["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "User3.overview", "offset": 0, "limit": 10}, "rowId": id("User3/Common/NumCoin"), "actionId": "edit", "values": map[string]any{"value": 7777.0}}
	res := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = res["revision"]
	p["operation"] = "undo"
	res = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	if res["dirty"] != false {
		t.Fatal(res)
	}
	p["revision"] = res["revision"]
	p["operation"] = "redo"
	res = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	p["revision"] = res["revision"]
	hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	d, e := Parse(b)
	if e != nil || d.source.Values["User3/Common/NumCoin"] != "7777" || d.source.Values["User1/Common/NumCoin"] != "123" {
		t.Fatal(e)
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
}
