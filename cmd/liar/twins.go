package main

import "slices"

// twin pairs a command with the MCP tool that answers what the command prints.
// Every agent-facing capability is on both surfaces or on neither. This is the
// one list that says which is which. Each command carries its entry as the
// mcp.tool annotation. The tool descriptions and liar mcp --help take the
// command names from it. A test holds it to the tools the server lists.
//
// A tool that asks the running mock for something has no command. Its twin is
// a request that a shell sends with curl. The mock already answers it over
// HTTP, and a command would only be a client for one URL.
type twin struct {
	command string // the liar command; "" when the twin is a request to the mock
	// also lists every other command whose output the tool answers, such as
	// liar check beside liar routes.
	also []string
	tool string // the MCP tool; "" when the command has none
	cli  string // the command line whose output the tool's answer is held to
	// fields maps a field of the tool's answer to the command line whose
	// outcome the field reports.
	fields map[string]string
	// args maps an argument of the tool to the command line that the
	// argument runs instead.
	args map[string]string
	// summary is the line that liar mcp --help shows for the tool.
	summary string
	// noTool gives the reason why a command has no tool.
	noTool string
}

// mcpToolAnnotation is the cobra annotation that records a command's twin. Its
// value is the tool's name, or noToolAnnotation.
const (
	mcpToolAnnotation = "mcp.tool"
	noToolAnnotation  = "none"
)

const (
	routesCmdLine = "liar routes"
	checkCmdLine  = "liar check"
	logCmdLine    = "liar serve --verbose"
	storeCmdLine  = "curl <base>/_liar/store"
	resetCmdLine  = "curl -X DELETE <base>/_liar/store"
	docsCmdLine   = "liar docs"
	testCmdLine   = "liar test"
)

// twins lists the twins in the order that liar mcp --help lists the tools.
var twins = []twin{
	{
		command: "routes", also: []string{"check"}, tool: "routes", cli: routesCmdLine,
		fields: map[string]string{"valid": checkCmdLine},
		summary: "the route table, as '" + routesCmdLine + "' prints it, the warnings it prints beside it, " +
			"whether there are none (the exit 0 of '" + checkCmdLine + "'), any load error verbatim, " +
			"and the base URL the mock is served on",
	},
	{
		command: "serve", tool: "log", cli: logCmdLine,
		summary: "the requests the mock answered after a cursor, the exchange '" + logCmdLine + "' prints, " +
			"as JSON; the last 200 are kept",
	},
	{
		tool: "store", cli: storeCmdLine,
		args: map[string]string{"reset": resetCmdLine},
		summary: "the data the mock has stored, as '" + storeCmdLine + "' answers it; with reset, put back to " +
			"the initial store first, as '" + resetCmdLine + "' does",
	},
	{
		command: "test", tool: "test", cli: testCmdLine,
		args: map[string]string{
			"coverage": testCmdLine + " --coverage",
			"spec":     testCmdLine + " --coverage --spec <spec>",
		},
		summary: "the mock's tests/ run, as '" + testCmdLine + "' prints it: each step that failed and the " +
			"count; with coverage, as '" + testCmdLine + " --coverage' prints it, also each element of the OpenAPI spec " +
			"still open, what shows it and the file to write it in",
	},
	{
		command: "docs", tool: "docs", cli: docsCmdLine,
		summary: "the agent skill, or one reference topic, as '" + docsCmdLine + "' prints it",
	},
	// MCP's tools exercise and read a mock. An agent that has liar mcp also
	// has a shell to write a mock with.
	{command: "init", noTool: "it writes files into the user's tree"},
	{command: "import", noTool: "it writes files into the user's tree"},
	{command: "export", noTool: "it writes files into the user's tree"},
	{command: "mcp", noTool: "it is the MCP server the tools are served by"},
	{command: "eval", noTool: "it evaluates a file apart from the mock, which is what the tools read"},
	{command: "version", noTool: "the MCP handshake names the version already, as serverInfo.version"},
}

// twinOf returns the entry in twins for command, and reports whether there is
// one.
func twinOf(command string) (twin, bool) {
	for _, t := range twins {
		if t.command == command || slices.Contains(t.also, command) {
			return t, true
		}
	}
	return twin{}, false
}

// toolTwin returns the entry in twins for an MCP tool. Every tool has one, and
// the test that walks the tools checks this.
func toolTwin(tool string) twin {
	for _, t := range twins {
		if t.tool == tool {
			return t
		}
	}
	return twin{}
}

func (t twin) toolOrNone() string {
	if t.tool == "" {
		return noToolAnnotation
	}
	return t.tool
}
