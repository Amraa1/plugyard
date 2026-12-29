package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Amraa1/plugyard/internal/model"
)

// LibraryModel is a Chargerfile in the workspace's models folder.
type LibraryModel struct {
	// File is its name in that folder.
	File string
	Path string
	Text []byte
	// Model is nil when the file is not a valid Chargerfile, for the reason
	// Problem.
	Model   *model.Model
	Problem error
}

// ReadyMade is the text that a ready-made model has as a file of its own.
func ReadyMade(g model.Generic) []byte {
	return []byte(schemaLine("chargerfile") + g.Chargerfile)
}

// Models returns the Chargerfiles of the library, by file name.
func (w Workspace) Models() ([]LibraryModel, error) {
	entries, err := os.ReadDir(filepath.Join(w.Root, "models"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []LibraryModel
	for _, entry := range entries {
		if IsChargerfileName(entry.Name()) || isYAML(entry.Name()) {
			if m, err := w.Model(entry.Name()); err == nil {
				all = append(all, m)
			}
		}
	}
	return all, nil
}

func isYAML(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".yaml" || ext == ".yml"
}

// IsChargerfileName recognizes the names Chargerfiles have without an
// extension of their own, such as Chargerfile and fast.Chargerfile.
func IsChargerfileName(name string) bool {
	return strings.Contains(strings.ToLower(name), "chargerfile")
}

// Model reads one Chargerfile of the library. It returns an error only when
// there is no such file.
func (w Workspace) Model(file string) (LibraryModel, error) {
	m := LibraryModel{File: file, Path: filepath.Join(w.Root, "models", file)}
	if file == "" || filepath.Base(file) != file || strings.ContainsAny(file, `/\:`) || !w.Contains(m.Path) {
		return m, fmt.Errorf("the library has no model %q", file)
	}
	var err error
	if m.Text, err = readFile(m.Path); err != nil {
		return m, err
	}
	m.Model, m.Problem = model.Parse(m.Text)
	return m, nil
}

// AddModel saves a Chargerfile to the library under a file name made from the
// given one. It uses an identical file of that name as it is, and never
// writes over another.
func (w Workspace) AddModel(name string, text []byte) (LibraryModel, error) {
	if _, err := model.Parse(text); err != nil {
		return LibraryModel{}, err
	}
	name = folderName(name)
	if !isYAML(name) && !IsChargerfileName(name) {
		name += ".yaml"
	}
	files := &written{}
	path, err := w.addModel(files, name, text)
	if err != nil {
		files.undo()
		return LibraryModel{}, err
	}
	return w.Model(filepath.Base(path))
}

// ReadModel reads a Chargerfile anywhere on the machine.
func ReadModel(path string) ([]byte, error) {
	text, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if _, err := model.Parse(text); err != nil {
		return nil, fmt.Errorf("it is not a valid Chargerfile: %w", err)
	}
	return text, nil
}

// WriteModel writes a new Chargerfile.
func WriteModel(m NewModel) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString(schemaLine("chargerfile"))
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return out.Bytes(), enc.Close()
}

// NewModel is what a Chargerfile needs to declare, and the supply.
type NewModel struct {
	Vendor   string    `yaml:"vendor"`
	Model    string    `yaml:"model"`
	Firmware string    `yaml:"firmware"`
	OCPP     string    `yaml:"ocpp"`
	Phases   int       `yaml:"phases"`
	Voltage  float64   `yaml:"voltage"`
	EVSEs    []NewEVSE `yaml:"evses"`
}

type NewEVSE struct {
	ID         int            `yaml:"id"`
	MaxPower   string         `yaml:"maxPower"`
	Connectors []NewConnector `yaml:"connectors,flow"`
}

type NewConnector struct {
	Type string `yaml:"type"`
}

// RenameModel changes the model name in a Chargerfile and nothing else.
func RenameModel(text []byte, name string) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(text, &root); err != nil {
		return nil, err
	}
	if len(root.Content) == 0 {
		return nil, errors.New("the file is empty")
	}
	node := field(root.Content[0], "model")
	if node == nil || node.Kind != yaml.ScalarNode {
		return nil, errors.New("the file has no model name")
	}
	renamed, err := replaceScalar(string(text), node, name)
	return []byte(renamed), err
}

// ExportModel copies a Chargerfile of the library to a folder that exists. It
// never writes over a file.
func (w Workspace) ExportModel(file, folder string) (string, error) {
	m, err := w.Model(file)
	if err != nil {
		return "", err
	}
	return exportText(m.File, folder, m.Text)
}

// ExportReadyMade writes a ready-made model as a file to a folder that exists.
func ExportReadyMade(g model.Generic, folder string) (string, error) {
	return exportText(g.ID+".yaml", folder, ReadyMade(g))
}

func exportText(name, folder string, text []byte) (string, error) {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", folder)
	}
	files := &written{}
	path := filepath.Join(folder, name)
	if err := files.create(path, text, 0o644); err != nil {
		files.undo()
		return "", err
	}
	return path, nil
}

// LoadModel reads and checks a Chargerfile anywhere on the machine.
func LoadModel(path string) (*model.Model, error) {
	text, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return model.Parse(text)
}
