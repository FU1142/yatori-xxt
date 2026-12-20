package course

import (
	"testing"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func TestDocumentsFromCardDescriptionFiltersSupportedDocuments(t *testing.T) {
	chapter := aggregation.KnowledgeItem{ID: 1001, Label: "1.1", Name: "绪论"}
	description := `<p>
		<iframe data="{&quot;objectid&quot;:&quot;obj-ppt&quot;,&quot;name&quot;:&quot;课件.pptx&quot;,&quot;type&quot;:&quot;.pptx&quot;,&quot;size&quot;:123456}" module="insertdoc"></iframe>
		<iframe data="{&quot;objectid&quot;:&quot;obj-word&quot;,&quot;name&quot;:&quot;讲义.docx&quot;,&quot;type&quot;:&quot;.docx&quot;}" module="insertdoc"></iframe>
		<iframe data="{&quot;objectid&quot;:&quot;obj-pdf&quot;,&quot;name&quot;:&quot;材料.pdf&quot;}" module="insertdoc"></iframe>
		<iframe data="{&quot;objectid&quot;:&quot;obj-video&quot;,&quot;name&quot;:&quot;视频.mp4&quot;,&quot;type&quot;:&quot;.mp4&quot;}" module="insertvideo"></iframe>
	</p>`

	documents := documentsFromCardRoot(parseCardDescription(description), chapter)
	if len(documents) != 3 {
		t.Fatalf("documents length = %d, want 3", len(documents))
	}
	if documents[0].Type != "ppt" || documents[0].Extension != "pptx" || documents[0].Size != 123456 {
		t.Fatalf("ppt document = %#v", documents[0])
	}
	if documents[1].Type != "word" || documents[2].Type != "pdf" {
		t.Fatalf("document types = %#v", documents)
	}
	for _, document := range documents {
		if document.ChapterID != chapter.ID || document.ChapterLabel != chapter.Label || document.ChapterName != chapter.Name {
			t.Fatalf("chapter fields not copied: %#v", document)
		}
	}
}
