package log

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileWriter(t *testing.T) {
	const text string = "hello file writer!\n"
	filename := filepath.Join(tempLogDir(t), "file-output.log")

	w := &FileWriter{
		Filename: filename,
	}
	_, err := wlprintf(w, InfoLevel, text)
	if err != nil {
		t.Fatalf("file writer error: %+v", err)
	}

	// _ = w.Rotate()
	w.Close()

	matches, err := filepath.Glob(filepath.Join(filepath.Dir(filename), "file-output.*.log"))
	if err != nil {
		t.Fatalf("filepath glob error: %+v", err)
	}
	if len(matches) == 0 {
		t.Fatal("filepath glob return empty")
	}

	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read file error: %+v", err)
	}

	if string(data) != text {
		t.Fatalf("read file content mismath: data=[%s], text=[%s]", data, text)
	}
}

func TestFileWriterResume(t *testing.T) {
	const existing = "existing\n"

	t.Run("append to current file", func(t *testing.T) {
		dir := tempLogDir(t)
		filename := filepath.Join(dir, "file-output.log")
		name := "file-output.existing.log"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("before\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(name, filename); err != nil {
			t.Fatal(err)
		}

		var resumed string
		calls := 0
		resume := func(filename string) bool {
			resumed = filename
			calls++
			return true
		}
		w := &FileWriter{
			Filename: filename,
			Resume:   resume,
		}
		if _, err := w.Write([]byte("after\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("again\n")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		w = &FileWriter{
			Filename: filename,
			Resume:   resume,
		}
		if _, err := w.Write([]byte("restarted\n")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}

		if resumed != name {
			t.Fatalf("resume filename = %q, want %q", resumed, name)
		}
		if calls != 2 {
			t.Fatalf("resume calls = %d, want 2", calls)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), "before\nafter\nagain\nrestarted\n"; got != want {
			t.Fatalf("file contents = %q, want %q", got, want)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 2 {
			t.Fatalf("directory contains %d entries, want 2", len(entries))
		}
	})

	t.Run("fallback conditions", func(t *testing.T) {
		write := func(t *testing.T, path, contents string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
				t.Fatal(err)
			}
		}
		tests := []struct {
			name       string
			target     string
			setup      func(t *testing.T, root, dir string) int64
			wantCalled int
			wantTarget string
		}{
			{
				name:   "callback rejects",
				target: "file-output.rejected.log",
				setup: func(t *testing.T, _, dir string) int64 {
					write(t, filepath.Join(dir, "file-output.rejected.log"), existing)
					return 0
				},
				wantCalled: 1,
				wantTarget: existing,
			},
			{
				name:   "target is full",
				target: "file-output.full.log",
				setup: func(t *testing.T, _, dir string) int64 {
					write(t, filepath.Join(dir, "file-output.full.log"), existing)
					return int64(len(existing))
				},
				wantTarget: existing,
			},
			{
				name:   "target path escapes directory",
				target: "../outside.log",
				setup: func(t *testing.T, root, _ string) int64 {
					write(t, filepath.Join(root, "outside.log"), "outside\n")
					return 0
				},
				wantTarget: "outside\n",
			},
			{
				name:   "target is directory",
				target: "file-output.directory.log",
				setup: func(t *testing.T, _, dir string) int64 {
					if err := os.Mkdir(filepath.Join(dir, "file-output.directory.log"), 0755); err != nil {
						t.Fatal(err)
					}
					return 0
				},
			},
			{
				name:   "target is missing",
				target: "file-output.missing.log",
				setup: func(t *testing.T, _, _ string) int64 {
					return 0
				},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				root := tempLogDir(t)
				dir := filepath.Join(root, "logs")
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				filename := filepath.Join(dir, "file-output.log")
				maxSize := tt.setup(t, root, dir)
				if err := os.Symlink(tt.target, filename); err != nil {
					t.Fatal(err)
				}

				calls := 0
				w := &FileWriter{
					Filename:   filename,
					MaxSize:    maxSize,
					TimeFormat: "new",
					Resume: func(string) bool {
						calls++
						return false
					},
				}
				if _, err := w.Write([]byte("message\n")); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}

				if calls != tt.wantCalled {
					t.Fatalf("resume calls = %d, want %d", calls, tt.wantCalled)
				}
				data, err := os.ReadFile(filepath.Join(dir, "file-output.new.log"))
				if err != nil {
					t.Fatal(err)
				}
				if got, want := string(data), "message\n"; got != want {
					t.Fatalf("new file contents = %q, want %q", got, want)
				}
				if tt.wantTarget != "" {
					data, err := os.ReadFile(filepath.Join(dir, tt.target))
					if err != nil {
						t.Fatal(err)
					}
					if got, want := string(data), tt.wantTarget; got != want {
						t.Fatalf("target contents = %q, want %q", got, want)
					}
				}
			})
		}
	})

	t.Run("resume then rotate by size", func(t *testing.T) {
		dir := tempLogDir(t)
		filename := filepath.Join(dir, "file-output.log")
		name := "file-output.existing.log"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("existing\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(name, filename); err != nil {
			t.Fatal(err)
		}

		w := &FileWriter{
			Filename:   filename,
			MaxSize:    int64(len("existing\n")) + 4,
			TimeFormat: "new",
			Header: func(os.FileInfo) []byte {
				return []byte("header\n")
			},
			Resume: func(string) bool { return true },
		}
		if _, err := w.Write([]byte("more\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("next\n")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("second Close failed: %v", err)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), "existing\nmore\n"; got != want {
			t.Fatalf("resumed file contents = %q, want %q", got, want)
		}
		data, err = os.ReadFile(filepath.Join(dir, "file-output.new.log"))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), "header\nnext\n"; got != want {
			t.Fatalf("rotated file contents = %q, want %q", got, want)
		}
		waitLogSymlink(t, filename, "file-output.new.log")
	})

	t.Run("target replacement is rejected", func(t *testing.T) {
		dir := tempLogDir(t)
		filename := filepath.Join(dir, "file-output.log")
		name := "file-output.existing.log"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("original\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(name, filename); err != nil {
			t.Fatal(err)
		}

		w := &FileWriter{
			Filename:   filename,
			TimeFormat: "new",
			Resume: func(string) bool {
				if err := os.Remove(path); err != nil {
					t.Error(err)
					return false
				}
				if err := os.WriteFile(path, []byte("replacement\n"), 0644); err != nil {
					t.Error(err)
					return false
				}
				return true
			},
		}
		if _, err := w.Write([]byte("message\n")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), "replacement\n"; got != want {
			t.Fatalf("replacement contents = %q, want %q", got, want)
		}
		data, err = os.ReadFile(filepath.Join(dir, "file-output.new.log"))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), "message\n"; got != want {
			t.Fatalf("new file contents = %q, want %q", got, want)
		}
	})

	t.Run("ignored when ProcessID is set", func(t *testing.T) {
		dir := tempLogDir(t)
		filename := filepath.Join(dir, "file-output.log")
		name := "file-output.existing.log"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(existing), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(name, filename); err != nil {
			t.Fatal(err)
		}

		calls := 0
		w := &FileWriter{
			Filename:   filename,
			TimeFormat: "new",
			ProcessID:  true,
			Resume: func(string) bool {
				calls++
				return true
			},
		}
		if _, err := w.Write([]byte("message\n")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}

		if calls != 0 {
			t.Fatalf("resume calls = %d, want 0", calls)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), existing; got != want {
			t.Fatalf("existing file contents = %q, want %q", got, want)
		}
		pidPath := filepath.Join(dir, fmt.Sprintf("file-output.new.%d.log", pid))
		data, err = os.ReadFile(pidPath)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data), "message\n"; got != want {
			t.Fatalf("pid file contents = %q, want %q", got, want)
		}
	})
}

func waitLogSymlink(t *testing.T, filename, target string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		got, err := os.Readlink(filename)
		if err == nil && got == target {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("log symlink = %q, %v; want %q", got, err, target)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestFileWriterRemoveAfterClose removes the log directory right after Close,
// like the cleanup of tempLogDir does. The rotation a write starts runs in the
// background, so the removal has to retry while it refreshes the log symlink.
func TestFileWriterRemoveAfterClose(t *testing.T) {
	const text string = "hello file writer!\n"

	for i := range 50 {
		dir := tempLogDir(t)
		filename := filepath.Join(dir, "file-output.log")

		w := &FileWriter{
			Filename: filename,
		}
		if _, err := wlprintf(w, InfoLevel, text); err != nil {
			t.Fatalf("iteration %d: file writer error: %+v", i, err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("iteration %d: close file writer error: %+v", i, err)
		}
		if err := removeLogDir(dir); err != nil {
			t.Fatalf("iteration %d: remove %s error: %+v", i, dir, err)
		}
	}
}

// removeLogDir removes a log directory, retrying while the background goroutine
// that FileWriter.rotate spawns refreshes the log symlink.
func removeLogDir(dir string) (err error) {
	for range 20 {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return err
}

// tempLogDir returns a temporary directory whose removal tolerates the
// background goroutine that FileWriter.rotate spawns to refresh the symlink.
func tempLogDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "log-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	t.Cleanup(func() {
		if err := removeLogDir(dir); err != nil {
			t.Logf("giving up removing %s: %v", dir, err)
		}
	})
	return dir
}

func TestFileWriterStderr(t *testing.T) {
	const text1 string = "hello file writer!\n"

	w := &FileWriter{}

	_, err := wlprintf(w, InfoLevel, text1)
	if err != nil {
		t.Fatalf("file writer error: %+v", err)
	}
}

func TestFileWriterCreate(t *testing.T) {
	const text1 string = "hello file writer!\n"

	w := &FileWriter{
		Filename: "/nonexists/output.log",
	}

	_, err := wlprintf(w, InfoLevel, text1)
	if err == nil {
		t.Fatalf("file writer should not write")
	}

	t.Logf("file writer return error: %+v", err)
}

func TestFileWriterEnsureFolder(t *testing.T) {
	var remove = func(dirname string) {
		matches, _ := filepath.Glob(dirname + "/*")
		for i := range matches {
			os.Remove(matches[i])
		}
		os.Remove(dirname)
	}

	filename := "logs/file-hostname.log"
	text1 := "1. hello file writer!\n"
	text2 := "2. hello file writer!\n"
	w := &FileWriter{
		Filename:     filename,
		EnsureFolder: true,
	}

	remove(filepath.Dir(filename))

	_, err := fmt.Fprint(w, text1)
	if err != nil {
		t.Logf("file writer return error: %+v", err)
	}

	remove(filepath.Dir(filename))

	_, err = fmt.Fprint(w, text1)
	if err != nil {
		t.Logf("file writer return error: %+v", err)
	}

	err = w.Rotate()
	if err != nil {
		t.Logf("file writer rotate error: %+v", err)
	}

	_, err = fmt.Fprint(w, text2)
	if err != nil {
		t.Logf("file writer return error: %+v", err)
	}

	err = w.Close()
	if err != nil {
		t.Logf("file writer return error: %+v", err)
	}

	remove(filepath.Dir(filename))
}

func TestFileWriterHostname(t *testing.T) {
	const filename string = "file-hostname.log"
	const text1 string = "1. hello file writer!\n"
	const text2 string = "2. hello file writer!\n"

	for _, hostname := range []bool{false, true} {
		for _, pid := range []bool{false, true} {
			w := &FileWriter{
				Filename:  filename,
				HostName:  hostname,
				ProcessID: pid,
			}

			_, err := wlprintf(w, InfoLevel, text1)
			if err != nil {
				t.Logf("file writer return error: %+v", err)
			}

			time.Sleep(time.Second)
			os.Setenv("USER", "root")
			_ = w.Rotate()
			w.Close()

			_, err = wlprintf(w, InfoLevel, text2)
			if err != nil {
				t.Logf("file writer return error: %+v", err)
			}

			w.Close()

			matches, _ := filepath.Glob("file-hostname.*.log")
			for i := range matches {
				os.Remove(matches[i])
			}

			os.Remove(filename)
		}
	}
}

func TestFileWriterRotate(t *testing.T) {
	const filename string = "file-rotate.log"
	const header string = "# I AM A FILEWRITER HEADER\n"
	const text1 string = "hello file writer!\n"
	const text2 string = "hello rotated file writer!\n"

	// trigger chown
	os.Setenv("USER", "root")

	w := &FileWriter{
		Filename:   filename,
		MaxBackups: 2,
		Header: func(_ os.FileInfo) []byte {
			return []byte(header)
		},
	}

	// text 1
	_, err := wlprintf(w, InfoLevel, text1)
	if err != nil {
		t.Fatalf("file writer error: %+v", err)
	}

	time.Sleep(time.Second)
	_ = w.Rotate()

	// text 2
	_, err = wlprintf(w, InfoLevel, text2)
	if err != nil {
		t.Fatalf("file writer error: %+v", err)
	}

	w.Close()

	matches, err := filepath.Glob("file-rotate.*.log")
	if err != nil {
		t.Fatalf("filepath glob error: %+v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("filepath glob return %+v number mismath", matches)
	}

	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read file error: %+v", err)
	}

	if string(data) != header+text1 {
		t.Fatalf("read file content mismath: data=[%s], text1=[%s]", data, text1)
	}

	data, err = os.ReadFile(matches[1])
	if err != nil {
		t.Fatalf("read file error: %+v", err)
	}

	if string(data) != header+text2 {
		t.Fatalf("read file content mismath: data=[%s], text2=[%s]", data, text2)
	}

	for i := range matches {
		err = os.Remove(matches[i])
		if err != nil {
			t.Fatalf("os remove %s error: %+v", matches[i], err)
		}
	}

	os.Remove(filename)
}

func TestFileWriterRotateBySize(t *testing.T) {
	const filename string = "file-rotate-by-size.log"
	const text string = "hello file writer!\n"

	w := &FileWriter{
		Filename:   filename,
		MaxSize:    int64(len(text)) + 2,
		MaxBackups: 2,
	}

	// text 1
	_, err := wlprintf(w, InfoLevel, text)
	if err != nil {
		t.Fatalf("file writer error: %+v", err)
	}

	matches, err := filepath.Glob("file-rotate-by-size.*.log")
	if err != nil {
		t.Fatalf("filepath glob error: %+v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("filepath glob return %+v number mismath", matches)
	}

	time.Sleep(time.Second)

	// text 2
	_, err = wlprintf(w, InfoLevel, text)
	if err != nil {
		t.Fatalf("file writer error: %+v", err)
	}

	matches, err = filepath.Glob("file-rotate-by-size.*.log")
	if err != nil {
		t.Fatalf("filepath glob error: %+v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("filepath glob return %+v number mismath", matches)
	}

	// mock
	os.Setenv("SUDO_UID", "1000")
	os.Setenv("SUDO_GID", "1000")

	// text 3 ~ 6
	for i := 3; i <= 6; i++ {
		_, err = wlprintf(w, InfoLevel, text)
		time.Sleep(time.Second)
		if err != nil {
			t.Fatalf("file writer error: %+v", err)
		}
	}

	matches, err = filepath.Glob("file-rotate-by-size.*.log")
	if err != nil {
		t.Fatalf("filepath glob error: %+v", err)
	}
	if len(matches) > w.MaxBackups+1 {
		t.Fatalf("filepath glob return %+v number mismath", matches)
	}

	w.Close()

	for i := range matches {
		err = os.Remove(matches[i])
		if err != nil {
			t.Fatalf("os remove %s error: %+v", matches[i], err)
		}
	}

	os.Remove(filename)
}

func TestFileWriterBackups(t *testing.T) {
	const filename string = "file-backup.log"

	w := &FileWriter{
		Filename:   filename,
		MaxBackups: 1,
	}

	time.Sleep(time.Second)
	_ = w.Rotate()

	time.Sleep(time.Second)
	_ = w.Rotate()
	w.Close()

	matches, err := filepath.Glob("file-backup.*.log")
	if err != nil {
		t.Fatalf("filepath glob error: %+v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("filepath glob return %+v number mismath", matches)
	}

	matches, _ = filepath.Glob("file-backup.*.log")
	for i := range matches {
		err = os.Remove(matches[i])
		if err != nil {
			t.Fatalf("os remove %s error: %+v", matches[i], err)
		}
	}

	os.Remove(filename)
}

func TestFileWriterFileargs(t *testing.T) {
	filename := "file-output.log"
	d := time.Date(2020, 8, 12, 16, 7, 0, 0, time.UTC)

	t.Run("neither hostname nor pid appears", func(t *testing.T) {
		w := &FileWriter{Filename: filename}
		expected := "file-output.2020-08-12T16-07-00.log"
		if name, _, _ := w.fileargs(d); name != expected {
			t.Fatalf("expected: %q, actual: %q", expected, name)
		}
	})
	t.Run("hostname or pid appears", func(t *testing.T) {
		origHost := hostname
		hostname = "shire"
		defer func() { hostname = origHost }()
		origPid := pid
		pid = 198400
		defer func() { pid = origPid }()

		w := &FileWriter{Filename: filename, HostName: true}

		cases := []struct {
			hostName  bool
			processID bool
			expected  string
		}{
			{hostName: true, expected: "file-output.2020-08-12T16-07-00.shire.log"},
			{processID: true, expected: "file-output.2020-08-12T16-07-00.198400.log"},
			{hostName: true, processID: true, expected: "file-output.2020-08-12T16-07-00.shire-198400.log"},
		}
		for _, c := range cases {
			w.HostName = c.hostName
			w.ProcessID = c.processID
			if name, _, _ := w.fileargs(d); name != c.expected {
				t.Fatalf("expected: %q, actual: %q", c.expected, name)
			}
		}
	})
}

func TestFileWriter_MaxSizeRotation_SingleVsMultiInstance(t *testing.T) {
	tempDir := tempLogDir(t)
	baseFilename := filepath.Join(tempDir, "rotation-test.log")

	type testCase struct {
		name           string
		timeFormat     string
		hostName       bool
		processID      bool
		expectFiles    int
		allowOversize  bool
		singleInstance bool
	}

	testCases := []testCase{
		{"_DayPrecision_MultiInstance", "2006-01-02", false, false, 1, true, false},
		{"_DayPrecision_SingleInstance", "2006-01-02", false, false, 1, true, true},
		{"_MsPrecision_MultiInstance", "2006-01-02T15-04-05.000", false, false, 4, false, false},
		{"_MsPrecision_SingleInstance", "2006-01-02T15-04-05", false, false, 1, true, true},
		{"HostName_DayPrecision_MultiInstance", "2006-01-02", true, false, 1, true, false},
		{"HostName_DayPrecision_SingleInstance", "2006-01-02", true, false, 1, true, true},
		{"HostName_MsPrecision_MultiInstance", "2006-01-02T15-04-05.000", true, false, 4, false, false},
		{"HostName_MsPrecision_SingleInstance", "2006-01-02T15-04-05", true, false, 1, true, true},
		{"ProcessID_DayPrecision_MultiInstance", "2006-01-02", false, true, 1, true, false},
		{"ProcessID_DayPrecision_SingleInstance", "2006-01-02", false, true, 1, true, true},
		{"ProcessID_MsPrecision_MultiInstance", "2006-01-02T15-04-05.000", false, true, 4, false, false},
		{"ProcessID_MsPrecision_SingleInstance", "2006-01-02T15-04-05", false, true, 1, true, true},
		{"HostNameProcessID_DayPrecision_MultiInstance", "2006-01-02", true, true, 1, true, false},
		{"HostNameProcessID_DayPrecision_SingleInstance", "2006-01-02", true, true, 1, true, true},
		{"HostNameProcessID_MsPrecision_MultiInstance", "2006-01-02T15-04-05.000", true, true, 4, false, false},
		{"HostNameProcessID_MsPrecision_SingleInstance", "2006-01-02T15-04-05", true, true, 1, true, true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			os.Remove(baseFilename)
			matches, _ := filepath.Glob(filepath.Join(tempDir, "rotation-test.*"))
			for _, m := range matches {
				os.Remove(m)
			}

			maxSize := int64(1024)
			maxBackups := 3
			dataChunkSize := 500
			iterations := 10
			dataChunk := make([]byte, dataChunkSize)
			for i := range dataChunk {
				dataChunk[i] = byte('A' + (i % 26))
			}
			dataChunk[dataChunkSize-1] = '\n'

			if tc.singleInstance {
				w := &FileWriter{
					Filename:   baseFilename,
					MaxSize:    maxSize,
					MaxBackups: maxBackups,
					TimeFormat: tc.timeFormat,
					HostName:   tc.hostName,
					ProcessID:  tc.processID,
				}
				for i := range iterations {
					_, err := w.Write(dataChunk)
					if err != nil {
						t.Fatalf("iteration %d: file write error: %+v", i, err)
					}
				}
				err := w.Close()
				if err != nil {
					t.Fatalf("error closing writer: %+v", err)
				}
			} else {
				for i := range iterations {
					w := &FileWriter{
						Filename:   baseFilename,
						MaxSize:    maxSize,
						MaxBackups: maxBackups,
						TimeFormat: tc.timeFormat,
						HostName:   tc.hostName,
						ProcessID:  tc.processID,
					}
					_, err := w.Write(dataChunk)
					if err != nil {
						t.Fatalf("iteration %d: file write error: %+v", i, err)
					}
					err = w.Close()
					if err != nil {
						t.Fatalf("iteration %d: error closing writer: %+v", i, err)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			time.Sleep(100 * time.Millisecond)

			pattern := filepath.Join(tempDir, "rotation-test*")
			matches, err := filepath.Glob(pattern)
			if err != nil {
				t.Fatalf("filepath glob error: %+v", err)
			}

			// Discard possible symlink (main log file symlink)
			filtered := matches[:0]
			for _, m := range matches {
				info, err := os.Lstat(m)
				if err == nil && (info.Mode()&os.ModeSymlink == 0) {
					filtered = append(filtered, m)
				}
			}
			matches = filtered

			if len(matches) != tc.expectFiles {
				t.Errorf("Expected %d log files, found %d. Files: %v", tc.expectFiles, len(matches), matches)
			}

			largestFileSize := int64(0)
			var largestFileName string
			for _, m := range matches {
				info, err := os.Stat(m)
				if err == nil && info.Size() > largestFileSize {
					largestFileSize = info.Size()
					largestFileName = filepath.Base(m)
				}
			}
			if !tc.allowOversize && largestFileSize > maxSize {
				t.Errorf("File %q size (%d bytes) exceeds MaxSize (%d bytes)", largestFileName, largestFileSize, maxSize)
			}
			if tc.allowOversize && largestFileSize <= maxSize {
				t.Errorf("Expected at least one oversized file, but largest file is %d bytes", largestFileSize)
			}
		})
	}
}
