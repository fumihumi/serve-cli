package preview

import (
	"strings"
	"testing"
)

func TestPreviewBounds(t *testing.T) {
	data := []byte("header\n" + strings.Repeat("row\n", maxCSVRows+100))
	table, notices := csvPreview(data, false)
	if strings.Count(table, "<tr>") != maxCSVRows+1 || len(notices) == 0 {
		t.Fatal("CSV row limit failed")
	}
	table, notices = csvPreview([]byte(strings.Repeat("cell,", maxCSVColumns+10)+"end\n"), false)
	if strings.Count(table, `scope="col"`) != maxCSVColumns+1 || len(notices) == 0 {
		t.Fatal("CSV column limit failed")
	}
	if _, notices := jsonPreview([]byte("{bad"), false); len(notices) == 0 {
		t.Fatal("invalid JSON not reported")
	}
	deep := []byte(strings.Repeat("[", 100) + "0" + strings.Repeat("]", 100))
	if canIndentJSON(deep) {
		t.Fatal("deep JSON would expand without bound")
	}
	_, notices = jsonPreview(deep, false)
	if len(notices) == 0 {
		t.Fatal("deep JSON fallback not explained")
	}
}
