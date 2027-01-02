package task

import (
	"slices"
	"strings"
	"testing"
)

const (
	qStory  = "1111111aaa"
	qSub    = "2222222bbb"
	qGrand  = "3333333ccc"
	qDone   = "4444444ddd"
	qReview = "5555555eee"
	qStub   = "6666666fff"
	qCat    = "7777777abc"
)

// queryBoard is category bugs with the story qStory, beneath it qSub, then
// qGrand; and outside the category qDone, qReview and an unreadable qStub.
func queryBoard(t *testing.T) *Board {
	t.Helper()
	b := NewBoardWith([]Snapshot{
		{ID: qCat, Title: "bugs", Labels: []string{KindPrefix + "category", OrdPrefix + "a"}},
		{ID: qStory, Title: "Sync the board", Labels: []string{"t:alias:a1", OrdPrefix + "a", CatPrefix + qCat}},
		{ID: qSub, Title: "Windows: SYNC fails", Description: "поиск падает",
			Labels: []string{"t:alias:b2", OrdPrefix + "a", ParentPrefix + qStory, "ui", "todo/ui"}},
		{ID: qGrand, Title: "Write it down", Labels: []string{"t:alias:c3", OrdPrefix + "a", ParentPrefix + qSub, "ui"},
			Comments: []Comment{{Body: "only a remark"}}},
		{ID: qDone, Title: "Old sync work", Closed: true, Labels: []string{"t:alias:d4", OrdPrefix + "b"}},
		{ID: qReview, Title: "Faster start", Labels: []string{"t:alias:e5", OrdPrefix + "c", StatusPrefix + "in-review"}},
	}, []Unreadable{{ID: qStub}})
	if b.Tasks[qStub] == nil || b.Tasks[qStory].CatID != qCat || b.Tasks[qGrand].ParentID != qSub {
		t.Fatalf("fixture: %+v, repairs %v", b.Tasks, b.Repairs)
	}
	return b
}

func TestQueryMatches(t *testing.T) {
	t.Parallel()

	b := queryBoard(t)
	for name, c := range map[string]struct {
		q    Query
		want []string
	}{
		"no filter is every open task": {Query{}, []string{qStory, qSub, qGrand, qReview}},
		"all adds the closed":          {Query{All: true}, []string{qStory, qSub, qGrand, qDone, qReview}},
		"text ignores case":            {Query{Text: "sync"}, []string{qStory, qSub}},
		"text finds closed with all":   {Query{Text: "sync", All: true}, []string{qStory, qSub, qDone}},
		"words in any order":           {Query{Text: "  fails \t windows "}, []string{qSub}},
		"every word is needed":         {Query{Text: "sync nowhere"}, nil},
		"words from two fields":        {Query{Text: "падает windows"}, []string{qSub}},
		"non-ASCII case":               {Query{Text: "ПОИСК"}, []string{qSub}},
		"alias":                        {Query{Text: "E5"}, []string{qReview}},
		"comments are not searched":    {Query{Text: "remark"}, nil},
		"alias/id":                     {Query{Text: "b2/2222222"}, []string{qSub}},
		"alias/id with a stale alias":  {Query{Text: "z9/2222222"}, []string{qSub}},
		"alias/id of no task":          {Query{Text: "b2/9999999"}, nil},
		"one status":                   {Query{Statuses: []Status{StatusInReview}}, []string{qReview}},
		"any of two statuses":          {Query{Statuses: []Status{StatusInReview, StatusDone}}, []string{qReview, qDone}},
		"a closed status needs no all": {Query{Statuses: []Status{StatusDone}}, []string{qDone}},
		"a status narrows all":         {Query{Statuses: []Status{StatusInReview}, All: true}, []string{qReview}},
		"label":                        {Query{Labels: []string{"ui"}}, []string{qSub, qGrand}},
		"every label is needed":        {Query{Labels: []string{"ui", "todo/ui"}}, []string{qSub}},
		"labels are exact":             {Query{Labels: []string{"todo"}}, nil},
		"labels keep case":             {Query{Labels: []string{"UI"}}, nil},
		"category at any depth":        {Query{Cat: qCat}, []string{qStory, qSub, qGrand}},
		"parent at any depth":          {Query{Parent: qStory}, []string{qSub, qGrand}},
		"filters narrow each other":    {Query{Text: "sync", Parent: qStory}, []string{qSub}},
		"tag":                          {Query{Text: "#ui"}, []string{qSub, qGrand}},
		"tag by prefix":                {Query{Text: "#tod"}, []string{qSub}},
		"tag ignores case":             {Query{Text: "#UI"}, []string{qSub, qGrand}},
		"tag is no substring":          {Query{Text: "#i"}, nil},
		"tag with a slash":             {Query{Text: "#todo/u"}, []string{qSub}},
		"every tag is needed":          {Query{Text: "#ui #todo"}, []string{qSub}},
		"tag and text in any order":    {Query{Text: "down #ui"}, []string{qGrand}},
		"lone # is any label":          {Query{Text: "#"}, []string{qSub, qGrand}},
		"tag does not look in texts":   {Query{Text: "#sync"}, nil},
		"tag sees no t: labels":        {Query{Text: "#t:"}, nil},
		"not a word":                   {Query{Text: "!sync"}, []string{qGrand, qReview}},
		"not a word, in any case":      {Query{Text: "!SYNC"}, []string{qGrand, qReview}},
		"not a word of a description":  {Query{Text: "!падает"}, []string{qStory, qGrand, qReview}},
		"a word and not another":       {Query{Text: "sync !windows"}, []string{qStory}},
		"not either of two words":      {Query{Text: "!sync !faster"}, []string{qGrand}},
		"not an alias/id":              {Query{Text: "!b2/2222222"}, []string{qStory, qGrand, qReview}},
		"not a tag":                    {Query{Text: "!#todo"}, []string{qStory, qGrand, qReview}},
		"a tag and not another":        {Query{Text: "#ui !#TODO"}, []string{qGrand}},
		"!# is no label":               {Query{Text: "!#"}, []string{qStory, qReview}},
		"lone ! does nothing":          {Query{Text: "! sync"}, []string{qStory, qSub}},
		"text and status":              {Query{Text: "sync", Statuses: []Status{StatusDone}}, []string{qDone}},
	} {
		match := c.q.Matcher(b)
		var got []string
		for id, tk := range b.Tasks {
			if match(tk) {
				got = append(got, id)
			}
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestHashInTextIsNoTag(t *testing.T) {
	t.Parallel()

	b := NewBoardWith([]Snapshot{{ID: qStory, Title: "Port C# to #go", Labels: []string{"t:alias:a1", OrdPrefix + "a"}}}, nil)
	for text, want := range map[string]bool{"c#": true, "go": true, "#go": false} {
		if got := (Query{Text: text}).Matcher(b)(b.Tasks[qStory]); got != want {
			t.Errorf("%q matches: %v, want %v", text, got, want)
		}
	}
}

func TestQueryEmpty(t *testing.T) {
	t.Parallel()

	for _, q := range []Query{{}, {Text: " \t "}, {Text: " ! "}, {All: true}} {
		if !q.Empty() {
			t.Errorf("%+v is not empty", q)
		}
	}
	for _, q := range []Query{{Text: "x"}, {Text: "!x"}, {Text: "!#"}, {Statuses: []Status{StatusPending}}, {Labels: []string{"x"}}, {Cat: "x"}, {Parent: "x"}} {
		if q.Empty() {
			t.Errorf("%+v is empty", q)
		}
	}
}

func TestParseStatuses(t *testing.T) {
	t.Parallel()

	got, err := ParseStatuses([]string{"in-review", "done"})
	if err != nil || !slices.Equal(got, []Status{StatusInReview, StatusDone}) {
		t.Errorf("got %v, %v", got, err)
	}
	_, err = ParseStatuses([]string{"done", "open"})
	if err == nil {
		t.Fatal("an unknown status is accepted")
	}
	for _, want := range []string{`"open"`, "pending", "in-progress", "in-review", "done", "cancelled"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %s", err, want)
		}
	}
}
