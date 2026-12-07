package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

func readFile(path string) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(resolved))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(filepath.Base(resolved))
}

func (o Options) writeSecret(name, contents string) error {
	dir := o.secretDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if !o.TestMode {
		if err := os.Chown(dir, 0, o.GID); err != nil {
			return err
		}
	}
	return o.atomicWrite(filepath.Join(dir, name), []byte(contents))
}

func (o Options) atomicWrite(path string, input []byte) error {
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".watchet-write-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = file.Chmod(0o640)
	if err == nil && !o.TestMode {
		err = file.Chown(0, o.GID)
	}
	if err == nil {
		_, err = file.Write(input)
	}
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	folder, err := parent.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}

func appendYAML(original []byte, proposed []backup.Source, secrets string) ([]byte, error) {
	if len(proposed) == 0 {
		return original, nil
	}
	var sources []backup.Source
	var err error
	if len(original) != 0 {
		sources, err = backup.ParseSources(bytes.NewReader(original), secrets)
		if err != nil {
			return nil, err
		}
	} else {
		original = []byte("sources:\n")
	}
	used := make(map[string]bool, len(sources))
	for _, source := range sources {
		used[source.Name] = true
	}
	indent := "  "
	for line := range strings.SplitSeq(string(original), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if strings.HasPrefix(trimmed, "- ") {
			indent = line[:len(line)-len(trimmed)]
			break
		}
	}
	var additions bytes.Buffer
	for _, source := range proposed {
		if used[source.Name] {
			continue
		}
		used[source.Name] = true
		fmt.Fprintf(&additions, "%s- name: %s\n", indent, quotedYAML(source.Name))
		yamlField(&additions, indent, "type", source.Type)
		yamlField(&additions, indent, "database", source.Database)
		yamlField(&additions, indent, "host", source.Host)
		yamlField(&additions, indent, "socket", source.Socket)
		yamlField(&additions, indent, "docker", source.Docker)
		if source.Port != 0 && (source.Host != "" || source.Type == "postgres" && source.Socket != "" && source.Port != 5432) {
			yamlField(&additions, indent, "port", strconv.Itoa(source.Port))
		}
		yamlField(&additions, indent, "user", source.User)
		yamlField(&additions, indent, "password_file", source.PasswordFile)
		yamlField(&additions, indent, "path", source.Path)
	}
	if additions.Len() == 0 {
		return original, nil
	}
	result := slicesCloneWithNewline(original)
	result = append(result, additions.Bytes()...)
	updated, err := backup.ParseSources(bytes.NewReader(result), secrets)
	if err != nil {
		return nil, err
	}
	for _, source := range updated[len(sources):] {
		if source.Error != "" {
			return nil, fmt.Errorf("%s: %s", source.Name, source.Error)
		}
	}
	return result, nil
}

func slicesCloneWithNewline(original []byte) []byte {
	result := bytes.Clone(original)
	if !bytes.HasSuffix(result, []byte{'\n'}) {
		result = append(result, '\n')
	}
	return result
}

func quotedYAML(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func yamlField(out io.Writer, indent, key, value string) {
	if value != "" {
		fmt.Fprintf(out, "%s  %s: %s\n", indent, key, quotedYAML(value))
	}
}
