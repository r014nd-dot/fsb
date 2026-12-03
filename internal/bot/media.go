package bot

import (
	"fmt"
	"mime"

	"github.com/gotd/td/tg"

	"github.com/r014nd-dot/fsb/internal/stream"
)

// fileFromMedia returns the download location, DC and metadata of a document or photo.
func fileFromMedia(media tg.MessageMediaClass) (tg.InputFileLocationClass, int, stream.File, bool) {
	switch m := media.(type) {
	case *tg.MessageMediaDocument:
		doc, ok := m.Document.(*tg.Document)
		if !ok {
			break
		}
		loc := &tg.InputDocumentFileLocation{ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference}
		return loc, doc.DCID, stream.File{UniqueID: doc.ID, Name: documentName(doc), MimeType: doc.MimeType, Size: doc.Size}, true
	case *tg.MessageMediaPhoto:
		photo, ok := m.Photo.(*tg.Photo)
		if !ok {
			break
		}
		thumb, size := largestPhotoSize(photo.Sizes)
		if thumb == "" {
			break
		}
		loc := &tg.InputPhotoFileLocation{ID: photo.ID, AccessHash: photo.AccessHash, FileReference: photo.FileReference, ThumbSize: thumb}
		return loc, photo.DCID, stream.File{UniqueID: photo.ID, Name: fmt.Sprintf("photo_%d.jpg", photo.ID), MimeType: "image/jpeg", Size: size}, true
	}
	return nil, 0, stream.File{}, false
}

func documentName(doc *tg.Document) string {
	for _, a := range doc.Attributes {
		if fn, ok := a.(*tg.DocumentAttributeFilename); ok && fn.FileName != "" {
			return fn.FileName
		}
	}
	ext := ""
	if exts, _ := mime.ExtensionsByType(doc.MimeType); len(exts) > 0 {
		ext = exts[0]
	}
	return fmt.Sprintf("file_%d%s", doc.ID, ext)
}

func largestPhotoSize(sizes []tg.PhotoSizeClass) (thumb string, size int64) {
	for _, s := range sizes {
		var n int
		var t string
		switch p := s.(type) {
		case *tg.PhotoSize:
			t, n = p.Type, p.Size
		case *tg.PhotoSizeProgressive:
			t = p.Type
			for _, v := range p.Sizes {
				n = max(n, v)
			}
		}
		if t != "" && int64(n) > size {
			thumb, size = t, int64(n)
		}
	}
	return thumb, size
}
