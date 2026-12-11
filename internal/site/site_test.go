package site

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"wahbook/internal/achievements"
	"wahbook/internal/catalog"
	"wahbook/internal/fantlab"
)

func TestBuild(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	covers := t.TempDir()
	os.WriteFile(filepath.Join(covers, "horus-rising.jpg"), []byte("jpeg"), 0o644)
	out := filepath.Join(t.TempDir(), "dist")

	ratings := &fantlab.File{Updated: "2026-10-30", Books: map[string]fantlab.Entry{
		"horus-rising": {Work: 36166, Rating: 7.84, Votes: 1185},
		"false-gods":   {Work: 36311, Rating: 10, Votes: 1}, // too few votes to show
	}}
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: covers, BasePath: "wahbook", APIBase: "https://api.example.com/", Ratings: ratings}); err != nil {
		t.Fatal(err)
	}

	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	index := read("index.html")
	for _, want := range []string{
		`href="/wahbook/static/style.css?v=`,     // base path applied; the version follows
		`src="/wahbook/covers/horus-rising.jpg"`, // existing cover linked
		`class="ph"`,                             // placeholder for books without a cover
		`id="siege"`, `id="primarchs"`,           // series sections
		`"https://api.example.com"`, // trailing slash trimmed, passed to JS
		"Horus Rising",
		"★ 7.84",                              // rating shown
		`href="https://fantlab.ru/work36166"`, // direct FantLab link
		"30.10.2026",
		`id="f-sort"`, `<option value="rating">Лучшие сначала</option>`, // sort selector
		`data-year="2006"`, `data-title="Возвышение Хоруса"`, `data-by="Дэн Абнетт"`, // what the sort reads from a card
		`<option value="Dan Abnett">Дэн Абнетт (9)</option>`,        // author filter: authors with their book counts
		`<option value="Nick Kyme">Ник Кайм (11)</option>`,          // an author who also edited three anthologies
		`<option value="Alan Merrett">Алан Меррет (1)</option>`,     // a co-author gets his own entry
		`<option value="Guy Haley">Гай Хейли (9)</option>`,          // eight novels and the co-authored artbook
		`<option value="Laurie Goulding">Лори Голдинг (4)</option>`, // editor only
		`data-authors="Nick Kyme|Lindsey Priestley"`,
		`<p class="by">Дэн Абнетт</p>`,              // Russian author first…
		`<p class="by-orig">Dan Abnett</p>`,         // …original spelling under it
		`Антология · ред. Ник Кайм, Линдси Пристли`, // editors of an anthology
		`data-summary="То было легендарное время.`,  // annotation reaches the card
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	if strings.Contains(index, "★ 10.00") {
		t.Error("a rating with a single vote must not be shown")
	}
	for _, gone := range []string{"goodreads", "lexicanum", "data-wiki", "Русская вики", `id="bd-links"`, "на FantLab"} {
		if strings.Contains(index, gone) {
			t.Errorf("index.html must not mention %q", gone)
		}
	}
	// Series rating: false-gods has too few votes, so the heresy series is rated by horus-rising alone.
	if !strings.Contains(index, `★ 7.84 <small>средняя оценка серии · оценено книг: 1 из 54</small>`) {
		t.Error("series rating missing or wrong")
	}
	if strings.Count(index, `class="series-rate"`) != 1 {
		t.Error("series without rated books must not show a rating")
	}
	for _, f := range []string{"404.html", "catalog.json", "static/app.js", "covers/horus-rising.jpg", ".nojekyll"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
}

func TestInitials(t *testing.T) {
	cases := map[string]string{
		"Horus Rising":                        "HR",
		"The Flight of the Eisenstein":        "TFE",
		"Roboute Guilliman: Lord of Ultramar": "RG",
		"A Thousand Sons":                     "ATS",
	}
	for in, want := range cases {
		if got := initials(in); got != want {
			t.Errorf("initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSeriesRatingIsMeanOfRatedBooks(t *testing.T) {
	cat, err := catalog.Parse([]byte(`
series: [{id: s, title: S}, {id: empty, title: E}]
books:
  - {series: s, title: A, author: X, year: 2000, kind: novel}
  - {series: s, title: B, author: X, year: 2000, kind: novel}
  - {series: s, title: C, author: X, year: 2000, kind: novel}
  - {series: empty, title: D, author: X, year: 2000, kind: novel}
`))
	if err != nil {
		t.Fatal(err)
	}
	ratings := &fantlab.File{Books: map[string]fantlab.Entry{
		"a": {Work: 1, Rating: 8.00, Votes: 100},
		"b": {Work: 2, Rating: 7.00, Votes: 6},
		"c": {Work: 3, Rating: 10, Votes: 2}, // below the vote threshold: ignored
	}}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/", Ratings: ratings}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if !strings.Contains(string(raw), "★ 7.50 <small>средняя оценка серии · оценено книг: 2 из 3</small>") {
		t.Errorf("mean of 8.00 and 7.00 should be 7.50 over 2 of 3 books")
	}
	if strings.Count(string(raw), `class="series-rate"`) != 1 {
		t.Error("the series without ratings must show none")
	}
}

func TestAchievementsAreEmbeddedForTheBrowser(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := achievements.Parse([]byte(`
ranks: [{at: 1, title: Неофит}, {at: all, title: Примарх}]
achievements:
  - {id: trilogy, group: Серии, title: Трилогия, description: Первые три книги., from: {books: [horus-rising, false-gods, galaxy-in-flames]}, levels: [{need: all, tier: silver}]}
`))
	if err != nil {
		t.Fatal(err)
	}
	build := func(r *achievements.Config) string {
		out := filepath.Join(t.TempDir(), "dist")
		if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/", Achievements: r}); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(filepath.Join(out, "index.html"))
		return string(raw)
	}

	with := build(rules)
	for _, want := range []string{`id="ach-data"`, `id="ach-btn"`, `id="ach-dialog"`, `"id":"trilogy"`, `"title":"Неофит"`, `"total":126`} {
		if !strings.Contains(with, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	without := build(nil)
	if strings.Contains(without, "ach-data") || strings.Contains(without, `id="ach-btn"`) {
		t.Error("without rules there must be no achievements UI")
	}

	// A broken rule fails the build instead of shipping a page that cannot work.
	bad, _ := achievements.Parse([]byte(`ranks: [{at: 1, title: A}]
achievements:
  - {id: x, group: g, title: T, description: D, from: {books: [no-such-book]}, levels: [{need: 1, tier: gold}]}
`))
	if err := Build(Config{Catalog: cat, OutDir: filepath.Join(t.TempDir(), "d"), CoversDir: t.TempDir(), BasePath: "/", Achievements: bad}); err == nil {
		t.Error("a rule that names an unknown book must fail the build")
	}
}

func TestTranslationMarkOnCards(t *testing.T) {
	snap := &fantlab.TranslationsFile{Updated: "2026-10-30", Books: map[string]fantlab.Translation{
		"horus-rising": {Translated: true, Translators: []string{"Ирина Савельева"}},
		"false-gods":   {Translated: true, Translators: []string{"Анна Иванова", "Пётр Сидоров"}},
		"warhawk":      {Translated: true}, // translated, translator unknown: nothing is invented
		"dreadwing":    {},
	}}
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/", Translations: snap}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(out, "index.html"))
	index := string(raw)
	for _, want := range []string{
		`<p class="tr tr-yes" title="Есть перевод на русский. Переводчик: Ирина Савельева">Есть перевод</p>`,
		`title="Есть перевод на русский. Переводчики: Анна Иванова, Пётр Сидоров"`,
		`<p class="tr tr-yes" title="Есть перевод на русский">Есть перевод</p>`,
		`<p class="tr tr-no" title="На русский язык не переведена">Нет перевода</p>`,
		`data-tr="yes"`, `data-tr="no"`,
		`id="f-tr"`, `<option value="yes">Есть перевод</option>`, `<option value="no">Нет перевода</option>`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	// The kind of translation is not shown any more.
	for _, gone := range []string{"Самиздат", "самиздат", "Издана на русском", "tr-published", "tr-fan"} {
		if strings.Contains(index, gone) {
			t.Errorf("index.html must not mention %q", gone)
		}
	}
	// A book with neither a snapshot entry nor an override has an unknown status and gets no line.
	if strings.Contains(index, `<p class="tr tr-"`) {
		t.Error("an unknown status must not render a line")
	}
	// `translation:` in books.yaml wins over the snapshot; these books are not on FantLab.
	for id, want := range map[string]string{"lupercal-s-war": "yes", "gnev-luperkalya": "yes", "wrath-of-terra": "no"} {
		b, ok := cat.Book(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		if status, _, _ := translationText(b, nil); status != want {
			t.Errorf("%s: override gives %q, want %q", id, status, want)
		}
	}
}

func TestEveryBookHasATranslationStatus(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := fantlab.LoadTranslations("../../data/translations.json")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, b := range cat.Books() {
		status, label, note := translationText(b, snap)
		if status == "" || label == "" || note == "" {
			t.Errorf("%s has no translation status: run `go run ./cmd/translations` or set `translation:` in books.yaml", b.ID)
		}
		counts[status]++
	}
	if counts["yes"] < 100 || counts["no"] < 3 {
		t.Errorf("suspicious distribution: %v", counts)
	}
}

func TestAnthologyContentsAreEmbedded(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	snap := &fantlab.ContentsFile{Updated: "2026-10-30", Books: map[string][]fantlab.Story{
		"cthonia-s-reckoning": {
			{Work: 11, Title: "Сыны Хтонии", Orig: "Sons of Cthonia", Authors: []string{"Джон Френч"}, Kind: "рассказ", Year: 2022, Rating: 7.4, Votes: 20},
			{Work: 12, Title: "Банды подземья", Authors: []string{"Гэри Клостер"}, Kind: "повесть", Year: 2022, Rating: 10, Votes: 2}, // too few votes
		},
		"horus-rising": {}, // a book with an empty list gets no block
	}}
	build := func(c *fantlab.ContentsFile) string {
		out := filepath.Join(t.TempDir(), "dist")
		if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/", Contents: c}); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(filepath.Join(out, "index.html"))
		return string(raw)
	}

	with := build(snap)
	for _, want := range []string{
		`id="contents-data"`, `id="bd-contents"`,
		`"cthonia-s-reckoning":[{"title":"Сыны Хтонии","orig":"Sons of Cthonia","authors":"Джон Френч","year":2022,"rating":"7.40","votes":20,"url":"https://fantlab.ru/work11"}`,
		`{"title":"Банды подземья","authors":"Гэри Клостер","kind":"повесть","year":2022,"url":"https://fantlab.ru/work12"}`, // no rating below the threshold; kind only for non-stories
	} {
		if !strings.Contains(with, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	if strings.Contains(with, `"horus-rising":[`) {
		t.Error("a book with no stories must not appear in the contents data")
	}
	if without := build(nil); strings.Contains(without, `id="contents-data"`) {
		t.Error("without contents there must be no data block")
	}
}

func TestEveryAnthologyHasContents(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := fantlab.LoadContents("../../data/contents.json")
	if err != nil {
		t.Fatal(err)
	}
	// Books FantLab does not know have no contents; everything else must.
	notOnFantLab := map[string]bool{"gnev-luperkalya": true}
	for _, b := range cat.Books() {
		if b.Kind != catalog.KindAnthology && b.Kind != catalog.KindCollection {
			continue
		}
		stories, ok := snap.Entry(b.ID)
		switch {
		case notOnFantLab[b.ID]:
			if ok {
				t.Errorf("%s: expected no contents", b.ID)
			}
		case !ok || len(stories) < 3:
			t.Errorf("%s has no contents: run `go run ./cmd/contents`", b.ID)
		}
	}
}

// Every universe gets its own page: the main one at the root, the others in a directory.
func TestBuildUniversePages(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/wahbook/"}); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	root, wh := read("index.html"), read("40k/index.html")

	for page, wants := range map[string][]string{
		"root": {`id="heresy"`, "Возвышение Хоруса", `<option value="Dan Abnett">`, "<title>Ересь Хоруса — Архив Империума</title>"},
		"40k":  {`id="dawn-of-fire"`, "Мстящий Сын", `<option value="Marc Collins">Марк Коллинз (1)</option>`, `<option value="Guy Haley">Гай Хейли (6)</option>`, "<title>Warhammer 40,000 — Архив Империума</title>"},
	} {
		html := map[string]string{"root": root, "40k": wh}[page]
		for _, want := range wants {
			if !strings.Contains(html, want) {
				t.Errorf("%s page lacks %q", page, want)
			}
		}
	}
	// the pages do not mix: no Heresy on the 40k page and no Dawn of Fire at the root
	for _, bad := range []string{`id="heresy"`, "Возвышение Хоруса", `<option value="Graham McNeill">`} {
		if strings.Contains(wh, bad) {
			t.Errorf("40k page must not contain %q", bad)
		}
	}
	for _, bad := range []string{`id="dawn-of-fire"`, "Мстящий Сын", `<option value="Andy Clark">`} {
		if strings.Contains(root, bad) {
			t.Errorf("root page must not contain %q", bad)
		}
	}
	// the switcher links both pages from both pages; assets are addressed from the site root
	for name, html := range map[string]string{"root": root, "40k": wh} {
		for _, want := range []string{`<a href="/wahbook/"`, `<a href="/wahbook/40k/"`, `href="/wahbook/static/style.css?v=`, `aria-current="page"`} {
			if !strings.Contains(html, want) {
				t.Errorf("%s page lacks %q", name, want)
			}
		}
	}
	// a backup file can hold marks from any page: both pages know every book
	for name, html := range map[string]string{"root": root, "40k": wh} {
		if !strings.Contains(html, `"avenging-son"`) || !strings.Contains(html, `"horus-rising"`) {
			t.Errorf("%s page must list the ids of all books for the backup import", name)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "404.html")); err != nil {
		t.Error("404.html is missing")
	}
}

// Ranks and achievements are about the main universe: 40k books are not counted.
func TestAchievementsIgnoreOtherUniverses(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := achievements.Load("../../data/achievements.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ratings, err := fantlab.Load("../../data/ratings.json") // some rules pick books by their rating
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/", Achievements: rules, Ratings: ratings}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "40k/index.html"} {
		b, _ := os.ReadFile(filepath.Join(out, name))
		html := string(b)
		i := strings.Index(html, `id="ach-data"`)
		if i < 0 {
			t.Fatalf("%s: no achievements data", name)
		}
		data := html[i:]
		data = data[:strings.Index(data, "</script>")]
		if strings.Contains(data, "avenging-son") {
			t.Errorf("%s: a 40k book got into the achievements data", name)
		}
		want := len(cat.Main().Books())
		if !strings.Contains(data, `"total":`+itoa(want)) {
			t.Errorf("%s: total must be %d (books of the main universe)", name, want)
		}
	}
}

func itoa(n int) string { return fmt.Sprint(n) }

// The URLs of the script and the styles carry a fingerprint, so a changed file is not
// shown from a stale cache; the same files give the same fingerprint on every page.
func TestAssetVersion(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/"}); err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`static/(?:style\.css|app\.js)\?v=([0-9a-f]{10})"`)
	seen := map[string]bool{}
	for _, name := range []string{"index.html", "40k/index.html", "404.html"} {
		b, _ := os.ReadFile(filepath.Join(out, name))
		m := re.FindAllStringSubmatch(string(b), -1)
		if len(m) == 0 {
			t.Fatalf("%s: assets have no version", name)
		}
		for _, x := range m {
			seen[x[1]] = true
		}
	}
	if len(seen) != 1 {
		t.Errorf("one build must have one version, got %v", seen)
	}
}

// A book with too few votes of its own shows the mean over the works in its contents; a book
// that has its own rating, or whose contents do not add up to enough votes, is left alone.
func TestRatingFromContents(t *testing.T) {
	cat, err := catalog.Load("../../data/books.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ratings := &fantlab.File{Updated: "2026-11-27", Books: map[string]fantlab.Entry{
		"hand-of-abaddon": {Work: 1942133, Rating: 4.33, Votes: 3}, // too few votes
		"avenging-son":    {Work: 1331448, Rating: 8.29, Votes: 31},
		"sea-of-souls":    {Work: 1807850, Rating: 7.83, Votes: 3},
	}}
	contents := &fantlab.ContentsFile{Books: map[string][]fantlab.Story{
		"hand-of-abaddon": {{Work: 1942133, Title: "Рука Абаддона", Rating: 4.33, Votes: 3}, {Work: 1942134, Title: "Дефрагментация", Kind: "рассказ", Rating: 5.33, Votes: 3}},
		"avenging-son":    {{Work: 1, Title: "A", Rating: 1, Votes: 50}, {Work: 2, Title: "B", Rating: 1, Votes: 50}},
		"sea-of-souls":    {{Work: 1807850, Title: "Море душ", Rating: 7.83, Votes: 3}, {Work: 3, Title: "Тяжкий труд", Rating: 6.75, Votes: 1}}, // 4 votes in all
	}}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Build(Config{Catalog: cat, OutDir: out, CoversDir: t.TempDir(), BasePath: "/", Ratings: ratings, Contents: contents}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "40k", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	card := func(id string) string {
		i := strings.Index(page, `data-id="`+id+`"`)
		if i < 0 {
			t.Fatalf("no card %s", id)
		}
		return page[i : i+strings.Index(page[i:], "</li>")]
	}

	if c := card("hand-of-abaddon"); !strings.Contains(c, `data-rating="4.83"`) || !strings.Contains(c, `data-votes="6"`) ||
		!strings.Contains(c, "среднее по её составу (произведений: 2)") || !strings.Contains(c, `href="https://fantlab.ru/work1942133"`) {
		t.Errorf("hand-of-abaddon must show the mean 4.83 of 6 votes with a note:\n%s", c)
	}
	if c := card("avenging-son"); !strings.Contains(c, `data-rating="8.29"`) || strings.Contains(c, "среднее по её составу") {
		t.Errorf("a book with its own rating keeps it:\n%s", c)
	}
	if c := card("sea-of-souls"); !strings.Contains(c, `data-rating=""`) || !strings.Contains(c, "нет оценок") {
		t.Errorf("not enough votes even in the contents: no rating:\n%s", c)
	}
	if strings.Contains(page, "оценено книг: 9 из 9") {
		t.Error("the series rating must not count a book rated only through its contents")
	}
}
