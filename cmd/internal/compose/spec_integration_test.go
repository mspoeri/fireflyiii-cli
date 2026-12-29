//go:build integration

package compose_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// object is a mapping of a YAML document.
type object = map[string]any

// route is an operation as the spec with the overlay describes it. It is read from the two YAML files and shares no
// code with the generated client, so it finds what the generator, its template or the adapter get wrong.
type route struct {
	id, method, path, summary string

	parameters []object // of the path and the query
	body       []string // content types, empty without a body
	schema     object   // of the body, nil without a body; can be a reference
	required   []string // body fields of x-ff3-required
	answers    []string // content types of the 2xx answers
	list       bool     // the field data of a 2xx answer is a list
}

// spec is the vendored spec with the overlay applied.
type spec struct{ document object }

func (s *WireSuite) readSpec() *spec {
	s.T().Helper()
	read := func(name string) object {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "firefly-iii", filepath.Base(name)))
		s.Require().NoError(err)
		var document object
		s.Require().NoError(yaml.Unmarshal(data, &document))

		return document
	}
	document := read("v1.yaml")
	for _, action := range objects(read("overlay.yaml")["actions"]) {
		target := text(action["target"])
		s.Require().True(s.overlay(document, target, action), "no node for %s", target)
	}

	return &spec{document: document}
}

// step is one part of an overlay target: .key, ['key'], [?@.key=='value'] or [?@=='value'].
var step = regexp.MustCompile(`\.(\w+)|\['([^']+)'\]|\[\?@\.(\w+)=='([^']+)'\]|\[\?@=='([^']+)'\]`)

// overlay applies an action to the node at target and reports whether there is one.
func (s *WireSuite) overlay(document object, target string, action object) bool {
	s.T().Helper()
	steps := step.FindAllStringSubmatch(target, -1)
	length := 1 // of the leading $
	for _, part := range steps {
		length += len(part[0])
	}
	s.Require().Equal(len(target), length, "a target of a new kind: %s", target)

	var node any = document
	set := func(any) {}
	for _, part := range steps {
		parent, setParent := node, set
		switch key := part[1] + part[2]; {
		case key != "":
			fields := mapping(parent)
			if fields[key] == nil {
				return false
			}
			node = fields[key]
			set = func(value any) {
				fields[key] = value
				if value == nil {
					delete(fields, key)
				}
			}
		default:
			list := listOf(parent)
			i := slices.IndexFunc(list, func(item any) bool {
				if part[3] != "" {
					return mapping(item)[part[3]] == part[4]
				}

				return item == part[5]
			})
			if i < 0 {
				return false
			}
			node = list[i]
			set = func(value any) {
				if value == nil {
					setParent(slices.Delete(list, i, i+1))
				} else {
					list[i] = value
				}
			}
		}
	}
	if update, ok := action["update"]; ok {
		set(merge(node, update))
	} else {
		set(nil) // the only other action is remove
	}

	return true
}

// merge returns node with update: mappings are merged, lists are joined, anything else is replaced.
func merge(node, update any) any {
	fields, list := mapping(node), listOf(node)
	switch {
	case fields != nil && mapping(update) != nil:
		for key, value := range mapping(update) {
			fields[key] = merge(fields[key], value)
		}

		return fields
	case list != nil && listOf(update) != nil:
		return slices.Concat(list, listOf(update))
	default:
		return update
	}
}

// routes returns the operations by their ID.
func (d *spec) routes() map[string]route {
	routes := map[string]route{}
	for path, item := range mapping(d.document["paths"]) {
		for _, method := range []string{"get", "post", "put", "delete", "patch"} {
			operation := mapping(mapping(item)[method])
			if operation == nil {
				continue
			}
			r := route{
				id: text(operation["operationId"]), method: strings.ToUpper(method), path: path,
				summary: text(operation["summary"]),
			}
			for _, parameter := range objects(operation["parameters"]) {
				if parameter = d.resolve(parameter); parameter["in"] != "header" {
					r.parameters = append(r.parameters, parameter)
				}
			}
			body := d.resolve(mapping(operation["requestBody"]))
			r.body = contentTypes(body)
			if len(r.body) > 0 {
				r.schema = mapping(mapping(mapping(body["content"])[r.body[0]])["schema"])
			}
			for _, name := range listOf(mapping(operation["requestBody"])["x-ff3-required"]) {
				r.required = append(r.required, text(name))
			}
			for status, answer := range mapping(operation["responses"]) {
				if strings.HasPrefix(status, "2") {
					answer := d.resolve(mapping(answer))
					r.answers = append(r.answers, contentTypes(answer)...)
					r.list = r.list || d.hasList(answer)
				}
			}
			routes[r.id] = r
		}
	}

	return routes
}

// hasList tells whether the field data of an answer is a list.
func (d *spec) hasList(answer object) bool {
	for _, content := range mapping(answer["content"]) {
		schema := d.resolve(mapping(mapping(content)["schema"]))
		if d.resolve(mapping(mapping(schema["properties"])["data"]))["type"] == "array" {
			return true
		}
	}

	return false
}

// resolve follows a reference such as #/components/schemas/Name.
func (d *spec) resolve(node object) object {
	reference, ok := node["$ref"].(string)
	if !ok {
		return node
	}
	target := d.document
	for key := range strings.SplitSeq(strings.TrimPrefix(reference, "#/"), "/") {
		target = mapping(target[key])
	}

	return d.resolve(target)
}

func contentTypes(node object) []string {
	return slices.Sorted(maps.Keys(mapping(node["content"])))
}

// mapping, listOf, objects and text return the value of a node, which is empty if the node is of another kind.
func mapping(node any) object {
	if value, ok := node.(object); ok {
		return value
	}

	return nil
}

func listOf(node any) []any {
	if value, ok := node.([]any); ok {
		return value
	}

	return nil
}

func objects(node any) []object {
	items := listOf(node)
	found := make([]object, 0, len(items))
	for _, item := range items {
		found = append(found, mapping(item))
	}

	return found
}

func text(node any) string {
	if value, ok := node.(string); ok {
		return value
	}

	return ""
}
