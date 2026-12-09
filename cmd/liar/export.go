package main

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/ph-s/liar/internal/buildinfo"
	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/scaffold"
)

const exportLong = `liar export: copy out what the binary holds.

  liar export skill [dir]  the agent skill, into .agents/skills/liar
  liar export libs [dir]   the built-in libraries, into .liar/lib

Neither starts a mock; 'liar init' and 'liar import' do.

Exit codes: 0 ok, 1 a failure, 2 usage.`

const exportSkillLong = `liar export skill: write the agent skill into a folder.

It writes the skill (SKILL.md and reference/, what 'liar docs' prints) and a
VERSION file holding the 'liar version' that wrote it, into [dir],
.agents/skills/liar by default. Agents differ in where they read skills:
Claude Code reads .claude/skills, so for it run
'liar export skill .claude/skills/liar'. That folder is liar's: running it
again replaces the copy. A file in it that is a symbolic link or a folder is
refused, with exit code 1, and then nothing is written.

Exit codes: 0 ok, 1 a failure, 2 usage.`

const exportLibsLong = `liar export libs: write the built-in libraries into a folder.

liar serves an import of liar/... from inside the binary. This writes those
libraries as liar/*.libsonnet, with liar/VERSION, a stamp of the 'liar
version' that wrote them and of the libraries themselves, into [dir],
.liar/lib by default: the folder to give an editor's Jsonnet language server
as its --jpath, since it cannot read the binary. That folder is liar's:
running it again replaces the copy. A file in it that is a symbolic link or a
folder is refused, with exit code 1, and then nothing is written. 'liar
check' and 'liar routes' warn when the stamp in .liar/lib/liar/VERSION beside
the router, or in lib/liar/VERSION beside a .liar/liar.jsonnet, is not the one
this binary writes.

Exit codes: 0 ok, 1 a failure, 2 usage.`

const defaultSkillDir = ".agents/skills/liar"

func newExportCmd(e env) *cobra.Command {
	c := &cobra.Command{
		Use:   "export skill|libs [dir]",
		Short: "copy the agent skill or the built-in libraries out of the binary",
		Long:  exportLong,
		Args:  cobra.ArbitraryArgs,
		// A bare "liar export", or one that names neither skill nor libs, is a
		// usage error that lists the choices. The alternative is help on stdout
		// and exit 0.
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usagef(c, "names what to export: skill or libs")
			}
			return usagef(c, "unknown export %q; it exports skill or libs", args[0])
		},
	}
	c.AddCommand(
		&cobra.Command{
			Use:   "skill [dir]",
			Short: "write the agent skill into .agents/skills/liar, or into dir",
			Long:  exportSkillLong,
			Args:  atMostOneDir,
			RunE: func(c *cobra.Command, args []string) error {
				wd, dir, err := exportDir(e, args, defaultSkillDir)
				if err != nil {
					return err
				}
				if err := scaffold.WriteSkill(wd, dir, buildinfo.Version(), c.OutOrStdout()); err != nil {
					return err
				}
				// The default folder belongs to no client. A user who writes to the
				// default folder gets a note about where Claude Code reads skills. The default stays as it is, because favouring one
				// client would break it for all the others.
				if dir == defaultSkillDir {
					fmt.Fprintf(c.ErrOrStderr(), "liar: Claude Code reads skills from .claude/skills, not %s; to write it there, run liar export skill .claude/skills/liar\n", defaultSkillDir)
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "libs [dir]",
			Short: "write the built-in libraries, for an editor's --jpath, into .liar/lib, or into dir",
			Long:  exportLibsLong,
			Args:  atMostOneDir,
			RunE: func(c *cobra.Command, args []string) error {
				wd, dir, err := exportDir(e, args, eval.DefaultBuiltinsDir)
				if err != nil {
					return err
				}
				stamp := eval.BuiltinStamp(buildinfo.Version())
				return scaffold.WriteBuiltins(wd, dir, eval.BuiltinFiles(), eval.BuiltinStampFile, stamp, c.OutOrStdout())
			},
		},
	)
	return c
}

// exportDir returns the working directory and the folder to export into. The
// folder is the first argument if there is one, and def otherwise. A relative
// folder is relative to the working directory.
func exportDir(e env, args []string, def string) (string, string, error) {
	wd, err := e.Dir()
	if err != nil {
		return "", "", err
	}
	if len(args) == 0 {
		return wd, def, nil
	}
	return wd, filepath.Clean(args[0]), nil
}

func atMostOneDir(c *cobra.Command, args []string) error {
	if len(args) > 1 {
		return usagef(c, "takes at most one folder, got %d", len(args))
	}
	return nil
}
