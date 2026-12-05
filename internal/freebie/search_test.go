package freebie

import "testing"

func TestBroadSearchParsersFilterNoise(t *testing.T) {
	hn := []byte(`{"hits":[{"title":"Free LLM API resources","url":"https://example.com/list","objectID":"1"},{"title":"Letting an LLM write robot programs","url":"https://example.com/robot","objectID":"2"}]}`)
	got := parseHN(hn)
	if len(got) != 1 || got[0].SourceName != "Hacker News" {
		t.Fatalf("HN parse: %+v", got)
	}
	gh := []byte(`{"items":[{"full_name":"owner/free-llm-api-list","html_url":"https://github.com/owner/free-llm-api-list","description":"Permanent free LLM APIs","stargazers_count":10},{"full_name":"owner/unrelated","html_url":"https://github.com/owner/unrelated","description":"A game engine"}]}`)
	g2 := parseGitHub(gh)
	if len(g2) != 1 || g2[0].Kind != "reference" {
		t.Fatalf("GitHub parse: %+v", g2)
	}
	if len(g2[0].Snippet) == 0 {
		t.Fatal("snippet missing")
	}
}

func TestRelevantReference(t *testing.T) {
	if !relevantReference("Free LLM API every model", "") {
		t.Fatal("relevant result rejected")
	}
	if relevantReference("Letting an LLM write robot programs", "") {
		t.Fatal("irrelevant result accepted")
	}
	if !relevantReference("Temporary free credits for AI inference", "") {
		t.Fatal("temporary offer rejected")
	}
}

func TestCatalogHasOfficialProviders(t *testing.T) {
	c := Catalog()
	if len(c) < 3 {
		t.Fatalf("catalog too small: %d", len(c))
	}
	for _, x := range c {
		if x.TrustClass != "addable" || x.APIBase == "" || x.SourceURL == "" {
			t.Fatalf("bad catalog entry: %+v", x)
		}
	}
}
