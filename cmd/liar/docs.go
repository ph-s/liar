package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/skill"
)

func docsLong() string {
	return fmt.Sprintf(`liar docs: print the agent skill, or one reference topic.

With no topic, liar docs prints the skill an AI coding agent reads before
driving liar: the same text 'liar mcp' sends as its instructions at
initialize, from the same copy embedded in this binary. It is there for an
agent with a shell and no MCP client.

A topic prints one reference page instead: detail the skill names but does
not carry on every turn. Topics: %s.

The MCP 'docs' tool answers both the same way.

Exit codes: 0 ok, 2 usage, an unknown topic included.`, strings.Join(skill.Topics(), ", "))
}

func newDocsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "docs [topic]",
		Short: "print the agent skill that mcp sends at startup",
		Long:  docsLong(),
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usagef(c, "takes at most one topic, got %s", strings.Join(args, " "))
			}
			return nil
		},
		RunE: func(c *cobra.Command, args []string) error {
			text := skill.Text
			if len(args) == 1 {
				var err error
				if text, err = skill.Topic(args[0]); err != nil {
					return usagef(c, "%v", err)
				}
			}
			_, err := io.WriteString(c.OutOrStdout(), text)
			return err
		},
	}
}
