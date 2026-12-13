package app

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

type dramaMeasuredWriter struct {
	target      io.Writer
	bytes       int64
	first       time.Duration
	started     time.Time
	cancel      context.CancelFunc
	cancelAfter int64
}

func (w *dramaMeasuredWriter) Write(data []byte) (int, error) {
	if w.bytes == 0 {
		w.first = time.Since(w.started)
	}
	n, err := w.target.Write(data)
	w.bytes += int64(n)
	if w.cancel != nil && w.bytes >= w.cancelAfter {
		w.cancel()
	}
	return n, err
}

func TestDramaLargeArchiveStreamsAndCancelsInsideOneResource(t *testing.T) {
	s, db := jianyingExportFixture(t)
	const size = int64(272 << 20)
	source, err := os.OpenFile(filepath.Join(s.dataDir, "resources", "r0.mp4"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = source.Truncate(size); err != nil {
		t.Fatal(err)
	}
	_ = source.Close()
	if err = db.Model(&model.Resource{}).Where("id = ?", "r0").Update("size", size).Error; err != nil {
		t.Fatal(err)
	}
	resource, err := s.repo.ResourceForUser("owner", "r0")
	if err != nil {
		t.Fatal(err)
	}
	archive := newDramaArchive("large.zip")
	if err = archive.addResource("large/data.bin", resource); err != nil {
		t.Fatal(err)
	}
	output, err := os.CreateTemp(t.TempDir(), "archive-*.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	writer := &dramaMeasuredWriter{target: output, started: time.Now()}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if err = s.WriteDramaArchive(t.Context(), "owner", archive, writer); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	if allocated >= uint64(size/4) {
		t.Fatalf("archive allocated a substantial copy of source: %d / %d", allocated, size)
	}
	reader, err := zip.NewReader(output, writer.bytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 1 || reader.File[0].UncompressedSize64 != uint64(size) {
		t.Fatal("wrong streamed ZIP entry")
	}
	entry, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	copied, err := io.Copy(io.Discard, entry)
	_ = entry.Close()
	if err != nil || copied != size {
		t.Fatalf("ZIP CRC/length: %d %v", copied, err)
	}
	t.Logf("source=%d zip=%d allocated=%d firstWrite=%s elapsed=%s crc=valid", size, writer.bytes, allocated, writer.first, time.Since(writer.started))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := &dramaMeasuredWriter{target: io.Discard, started: time.Now(), cancel: cancel, cancelAfter: 1 << 20}
	err = s.WriteDramaArchive(ctx, "owner", archive, stopped)
	if !errors.Is(err, context.Canceled) || stopped.bytes >= size/2 {
		t.Fatalf("cancellation did not interrupt resource stream: bytes=%d error=%v", stopped.bytes, err)
	}
	t.Logf("cancelled after %d bytes, no completed ZIP", stopped.bytes)
}
