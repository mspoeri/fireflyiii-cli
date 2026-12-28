package cli

import "slices"

// The types of this file carry the operations of a command group, `ff3 <group> <verb>`, between the packages that
// describe them, parse their arguments and run them. They hold data only; flags are parsed in the configuration
// package.

// ParamKind says how the flag of a parameter is given.
type ParamKind int

// The parameter kinds.
const (
	// ParamString is a flag with a value, given at most once.
	ParamString ParamKind = iota
	// ParamBool is a flag that needs no value, given at most once.
	ParamBool
	// ParamList is a flag that can be repeated.
	ParamList
)

// BodyKind says what the inputs of an operation are.
type BodyKind int

// The body kinds.
const (
	// BodyNone is an operation without inputs.
	BodyNone BodyKind = iota
	// BodyJSON takes any number of inputs, each a JSON document and a request of its own.
	BodyJSON
	// BodyBinary takes one input of raw bytes.
	BodyBinary
)

// ResultKind says what an operation writes to standard output.
type ResultKind int

// The result kinds.
const (
	ResultEmpty ResultKind = iota
	ResultJSON
	ResultBinary
)

// ArgSpec describes a mandatory positional argument.
type ArgSpec struct {
	Name  string
	Usage string
	// Mask is the text to show in place of the value, which is a secret. It is empty for any other argument.
	Mask string
}

// ParamSpec describes a flag of an operation.
type ParamSpec struct {
	Flag string
	// Name is the parameter name of the API, the key in [Invocation.Query].
	Name  string
	Usage string
	Kind  ParamKind
	// Type is the type word of a value in the help, for example "integer".
	Type string
	// Enum lists the accepted values, if they are limited.
	Enum     []string
	Required bool
}

// OperationSpec describes one verb of a command group.
type OperationSpec struct {
	Group       string
	Verb        string
	OperationID string
	Summary     string
	// Example is what follows the verb in an example call without --dry-run, empty for no example. The help shows it with
	// --dry-run first, so only an operation that changes something can have one.
	Example string
	Args    []ArgSpec
	Params  []ParamSpec
	Body    BodyKind
	// BodyFields are the top-level fields of a JSON body.
	BodyFields []string
	// BodyRequired are the fields of BodyFields that a body must contain, because their values are lost otherwise.
	BodyRequired []string
	// BodyShape is the output of --print-fields: the fields of a JSON body at every level, as JSON text.
	BodyShape string
	// BatchExample is an input line for the batch mode, for the help; empty without a batch mode.
	BatchExample string
	Results      []ResultKind
	// Changes tells whether the operation changes something, so that it has a dry run.
	Changes bool
	// Paged tells whether the operation answers with one page of a list, so that it can read all of them.
	Paged bool
	// Confirm tells whether the operation runs only with [Invocation.Yes] or as a dry run.
	Confirm bool
	// Tool marks a command that is no operation of the API, but combines several of them. OperationID is then the one
	// that changes something. A tool has no batch mode, and its dry run sends the requests that only read. It takes no
	// inputs: Body is [BodyNone], so there are no fields to print either.
	Tool bool
}

// Batch reports whether the operation has a batch mode: it is no tool, and its body and its results fit into lines of
// JSON.
func (s *OperationSpec) Batch() bool {
	return !s.Tool && s.Body != BodyBinary &&
		(!slices.Contains(s.Results, ResultBinary) || slices.Contains(s.Results, ResultJSON))
}

// Invocation is one run of an operation as given on the command line.
type Invocation struct {
	Group string
	Verb  string
	// Args are the values of the positional arguments, in the order of [OperationSpec.Args]; empty in batch mode.
	Args []string
	// Query holds the flag values by API parameter name; empty in batch mode.
	Query map[string][]string
	// Inputs are the input arguments for [ForEachInput].
	Inputs []string
	Batch  bool
	// PrintFields asks for [OperationSpec.BodyShape] instead of a run; everything but the group and the verb is empty.
	PrintFields bool
	// DryRun asks for the requests to be checked and printed instead of sent.
	DryRun bool
	// All asks for the entries of all pages of an operation with [OperationSpec.Paged].
	All bool
	// Yes confirms an operation with [OperationSpec.Confirm].
	Yes bool
}
