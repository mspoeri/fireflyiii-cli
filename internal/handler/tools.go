package handler

import (
	"context"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// toolGroup is the command group of the tools.
const toolGroup = "tools"

// typeText is the type word of a flag with a text in the help.
const typeText = "string"

// tool is a command that combines several operations: its description and its run, which finds the parsed command line
// in the inv of the [fireflyRun].
type tool struct {
	spec cli.OperationSpec
	run  func(r *fireflyRun, ctx context.Context) error
}

// tools returns the tools, sorted by verb.
func tools() []tool {
	return []tool{
		{spec: editTransactionsSpec(), run: (*fireflyRun).editTransactions},
		{spec: linkTransactionsSpec(), run: (*fireflyRun).linkTransactions},
	}
}

// ToolSpecs describes the tools as commands, sorted by verb. They are no operations of the API, so [FireflySpecs] does
// not have them.
func ToolSpecs() []cli.OperationSpec {
	all := tools()
	specs := make([]cli.OperationSpec, 0, len(all))
	for i := range all {
		spec := all[i].spec
		spec.Group, spec.Tool = toolGroup, true
		specs = append(specs, spec)
	}

	return specs
}

// runTool runs the tool of the command line.
func (r *fireflyRun) runTool(ctx context.Context) error {
	all := tools()
	for i := range all {
		if all[i].spec.Verb == r.spec.Verb {
			return all[i].run(r, ctx)
		}
	}

	return cli.UnknownVerbError(r.spec.Group, r.spec.Verb)
}
