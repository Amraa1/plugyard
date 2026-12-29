package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Amraa1/plugyard/internal/scenario"
)

func (w Workspace) scenarioFolder() string { return filepath.Join(w.Root, "scenarios") }

// Scenarios returns the scenario files of the workspace, in order.
func (w Workspace) Scenarios() ([]string, error) {
	entries, err := os.ReadDir(w.scenarioFolder())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		path := filepath.Join(w.scenarioFolder(), entry.Name())
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && isYAML(entry.Name()) {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// ReadScenario reads a scenario file anywhere on the machine. The scenario may
// have mistakes, but another kind of file is refused.
func ReadScenario(path string) ([]byte, error) {
	text, err := readFile(path)
	if err != nil {
		return nil, err
	}
	var top map[string]yaml.Node
	if err := yaml.Unmarshal(text, &top); err != nil {
		return nil, fmt.Errorf("%s is not a scenario file: it is not valid YAML", path)
	}
	_, steps := top["steps"]
	if _, site := top["chargers"]; site || !steps {
		return nil, fmt.Errorf("%s is not a scenario file: a scenario has a list of steps", path)
	}
	return text, nil
}

// NewScenario is the text a scenario starts from: one short charging session
// on every charger of the site it runs against.
func NewScenario(name string) []byte {
	quoted, _ := yaml.Marshal(name)
	return []byte(schemaLine("scenario") + "name: " + string(quoted) + `steps:
  - { at: 0s, charger: "*", do: plug, evse: 1 }
  - { at: 5s, charger: "*", do: tap, evse: 1, tag: 04A1B2C3 }
  - { at: 30m, charger: "*", do: unplug, evse: 1 }
`)
}

// AddScenario saves a new scenario under a file name made from the given one,
// and never writes over another file.
func (w Workspace) AddScenario(name string, text []byte) (string, error) {
	files := &written{}
	name = folderName(name)
	if !isYAML(name) {
		name += ".yaml"
	}
	path := filepath.Join(w.scenarioFolder(), name)
	err := files.mkdir(w.scenarioFolder())
	if err == nil {
		err = files.create(path, text, 0o644)
	}
	if err != nil {
		files.undo()
		return "", err
	}
	return path, nil
}

var stepNumber = regexp.MustCompile(`^step (\d+): (.*)`)

// CheckScenario checks the text of a scenario file.
func CheckScenario(text string) []Problem {
	_, err := scenario.Parse([]byte(text))
	if err == nil {
		return nil
	}
	var root yaml.Node
	var top *yaml.Node
	if yaml.Unmarshal([]byte(text), &root) == nil && len(root.Content) > 0 {
		top = root.Content[0]
	}
	var problems []Problem
	for _, message := range strings.Split(err.Error(), "\n") {
		if message == "yaml: unmarshal errors:" {
			continue
		}
		p := Problem{Message: message}
		if step := stepNumber.FindStringSubmatch(message); step != nil {
			number, _ := strconv.Atoi(step[1])
			p.Line, _ = walkPath(top, fmt.Sprintf("steps[%d].%s", number-1, step[2]))
		} else if at := atLine.FindStringSubmatch(strings.TrimSpace(message)); at != nil {
			p.Line, _ = strconv.Atoi(at[1])
			if key := unknownKey.FindStringSubmatch(message); key != nil {
				p.Message = "there is no setting " + strconv.Quote(key[1])
			} else if value := wrongKind.FindStringSubmatch(message); value != nil {
				p.Message = "a value has the wrong form"
				if value[1] != "" {
					p.Message = strconv.Quote(value[1]) + " has the wrong form"
				}
			} else {
				p.Message = strings.TrimPrefix(message, "yaml: ")
			}
		} else {
			p.Line, _ = walkPath(top, message)
		}
		problems = append(problems, p)
	}
	return problems
}
