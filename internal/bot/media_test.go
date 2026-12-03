package bot

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestFileFromDocument(t *testing.T) {
	doc := &tg.Document{ID: 7, AccessHash: 8, DCID: 4, MimeType: "video/mp4", Size: 123,
		Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}, &tg.DocumentAttributeFilename{FileName: "a.mp4"}}}
	loc, dc, f, ok := fileFromMedia(&tg.MessageMediaDocument{Document: doc})
	if !ok || dc != 4 || f.Name != "a.mp4" || f.Size != 123 || f.UniqueID != 7 || f.MimeType != "video/mp4" {
		t.Fatalf("got %v %d %+v", ok, dc, f)
	}
	if l, ok := loc.(*tg.InputDocumentFileLocation); !ok || l.ID != 7 || l.AccessHash != 8 {
		t.Errorf("loc %#v", loc)
	}

	doc.Attributes = nil
	if _, _, f, _ := fileFromMedia(&tg.MessageMediaDocument{Document: doc}); f.Name == "" || f.Name[:7] != "file_7." {
		t.Errorf("fallback name %q", f.Name)
	}
}

func TestFileFromPhotoPicksLargest(t *testing.T) {
	photo := &tg.Photo{ID: 9, DCID: 2, Sizes: []tg.PhotoSizeClass{
		&tg.PhotoStrippedSize{Type: "i"},
		&tg.PhotoSize{Type: "m", Size: 100},
		&tg.PhotoSizeProgressive{Type: "y", Sizes: []int{50, 900, 400}},
		&tg.PhotoSize{Type: "x", Size: 500},
	}}
	loc, _, f, ok := fileFromMedia(&tg.MessageMediaPhoto{Photo: photo})
	if !ok || f.Size != 900 || f.MimeType != "image/jpeg" {
		t.Fatalf("got %v %+v", ok, f)
	}
	if l := loc.(*tg.InputPhotoFileLocation); l.ThumbSize != "y" {
		t.Errorf("thumb %q", l.ThumbSize)
	}
}

func TestUnsupportedMedia(t *testing.T) {
	if _, _, _, ok := fileFromMedia(&tg.MessageMediaGeo{}); ok {
		t.Error("geo accepted")
	}
	if _, _, _, ok := fileFromMedia(&tg.MessageMediaDocument{}); ok {
		t.Error("empty document accepted")
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1536: "1.50 KiB", 5 << 30: "5.00 GiB"} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}
