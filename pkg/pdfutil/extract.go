package pdfutil

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/ledongthuc/pdf"
)

// lee un PDF y retorna todo su contenido de texto
// Maneja PDFs con multiples paginas y preserva el orden
func ExtractText(r io.ReadSeeker) (string, error) {
	// Get the size of the file effectively
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return "", fmt.Errorf("failed to determine pdf size: %w", err)
	}
	_, err = r.Seek(0, io.SeekStart)
	if err != nil {
		return "", fmt.Errorf("failed to reset pdf reader: %w", err)
	}

	// Ensure we have an io.ReaderAt
	readerAt, ok := r.(io.ReaderAt)
	if !ok {
		// Fallback: Read into memory if it doesn't support ReaderAt directly
		data, err := io.ReadAll(r)
		if err != nil {
			return "", fmt.Errorf("failed to read pdf to memory: %w", err)
		}
		readerAt = bytes.NewReader(data)
	}

	reader, err := pdf.NewReader(readerAt, size)
	if err != nil {
		return "", fmt.Errorf("pdf new reader: %w", err)
	}

	numPages := reader.NumPage()
	if numPages == 0 {
		return "", fmt.Errorf("pdf has no pages")
	}

	var buf strings.Builder
	buf.Grow(1024 * numPages) // preallocate ~1KB per page

	for pageNum := 1; pageNum <= numPages; pageNum++ {
		page := reader.Page(pageNum)
		// if page.V.IsNull() {
		// 	continue // empty page
		// }
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue // no fallar por una pagina
		}

		buf.WriteString(text)
		if pageNum < numPages {
			buf.WriteString("\n\n---\n\n") // separator between pages
		}
	}

	extracted := buf.String()
	if len(strings.TrimSpace(extracted)) == 0 {
		return "", fmt.Errorf("no text content found in pdf")
	}

	return extracted, nil
}

// helper para cuando haya un PDF en memoria
func ExtractTextFromBytes(data []byte) (string, error) {
	return ExtractText(bytes.NewReader(data))
}
