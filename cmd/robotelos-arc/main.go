// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/internal/version"
)

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "robotelos-arc",
		Short:         "Architecture corpus development tools",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	clikit.SetVersion(root, version.Get().String("robotelos-arc"))
	rootDir := "."
	manifestPath := "architecture/arc-import-manifest.tsv"
	root.PersistentFlags().StringVar(&rootDir, "root", rootDir, "repository root")
	root.PersistentFlags().StringVar(&manifestPath, "manifest", manifestPath, "import manifest path, relative to --root")
	root.AddCommand(newInventoryCommand(&rootDir, &manifestPath))
	root.AddCommand(newLintCommand(&rootDir))
	root.AddCommand(newGenerateCommand(&rootDir))
	root.AddCommand(newVerifyHistoryCommand(&rootDir))
	root.AddCommand(newHistoryIndexCommand(&rootDir))
	root.AddCommand(newPlanCommand(&rootDir))
	root.AddCommand(newAgentInitCommand(&rootDir))
	root.AddCommand(newAgentSkillsCommand(&rootDir))
	root.AddCommand(newAgentDoctorCommand(&rootDir))
	root.AddCommand(newSpecCommand(&rootDir))
	root.AddCommand(newConceptsCommand(&rootDir))
	root.AddCommand(newDeliveryCommand(&rootDir))
	root.AddCommand(newIssueCommand(&rootDir))
	root.AddCommand(&cobra.Command{
		Use:   "verify-import",
		Short: "Verify the imported corpus against its pinned per-file manifest",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			manifestFile := resolveFromRoot(rootDir, manifestPath)
			file, err := os.Open(manifestFile)
			if err != nil {
				return fmt.Errorf("open manifest: %w", err)
			}
			entries, err := arcspec.ReadManifest(file)
			closeErr := file.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return fmt.Errorf("close manifest: %w", closeErr)
			}
			if err := arcspec.VerifyImport(rootDir, entries); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "verified %d source entries: %d imported, %d deliberately omitted\n",
				len(entries), len(entries)-arcspec.CountOmitted(entries), arcspec.CountOmitted(entries))
			return err
		},
	})
	return root
}

func newVerifyHistoryCommand(rootDir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "verify-history",
		Short: "Verify historical architecture IDs remain present and unique",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			indexPath := filepath.Join(*rootDir, "architecture", "arc-history-index.tsv")
			if err := arcspec.VerifyHistoricalIDs(architectureRoot, indexPath); err != nil {
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "verified historical architecture IDs against the pinned origin index")
			return err
		},
	}
}

func newHistoryIndexCommand(rootDir *string) *cobra.Command {
	var sourceRepo, ref, output string
	cmd := &cobra.Command{
		Use:   "history-index",
		Short: "Regenerate the historical architecture ID index from a pinned origin Git history",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(sourceRepo) == "" {
				return errors.New("--source is required")
			}
			records, err := arcspec.GenerateHistoricalIDIndex(cmd.Context(), sourceRepo, ref)
			if err != nil {
				return err
			}
			indexPath := resolveFromRoot(*rootDir, output)
			if err := writeHistoricalIDIndexAtomic(indexPath, records); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "indexed %d historical architecture IDs through %s\n", len(records), ref)
			return err
		},
	}
	cmd.Flags().StringVar(&sourceRepo, "source", "", "path to the architecture source Git repository")
	cmd.Flags().StringVar(&ref, "ref", "HEAD", "source commit or ref to index")
	cmd.Flags().StringVar(&output, "output", "architecture/arc-history-index.tsv", "historical ID index output path")
	return cmd
}

func newGenerateCommand(rootDir *string) *cobra.Command {
	var outputDir, snapshotPath, asOf string
	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Generate deterministic Hugo architecture views",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(outputDir) == "" {
				return errors.New("--output is required")
			}
			model, err := arcspec.LoadModel(filepath.Join(*rootDir, "architecture", "arc"))
			if err != nil {
				return err
			}
			if err := useLegacyPublicRoutes(*rootDir, model); err != nil {
				return err
			}
			if err := model.UseCanonicalADRReferences(filepath.Join(*rootDir, "docs", "adr")); err != nil {
				return err
			}
			views, err := arcspec.RenderViews(model)
			if err != nil {
				return err
			}
			if snapshotPath != "" || asOf != "" {
				if err := addBacklogView(views, model, *rootDir, snapshotPath, asOf); err != nil {
					return err
				}
			}
			count := len(views)
			if err := arcspec.HideFolders(views, filepath.Join(*rootDir, "site", "content")); err != nil {
				return err
			}
			if err := arcspec.WriteViews(outputDir, views); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "generated %d Hugo architecture views\n", count)
			return err
		},
	}
	cmd.Flags().StringVar(&outputDir, "output", "", "new output directory for generated Hugo content")
	cmd.Flags().StringVar(&snapshotPath, "issue-snapshot", "", "optional reviewed public issue snapshot JSON")
	cmd.Flags().StringVar(&asOf, "snapshot-as-of", "", "explicit RFC3339 observation time for deterministic snapshot freshness")
	return cmd
}

func useLegacyPublicRoutes(root string, model *arcspec.Model) error {
	inventory, err := os.Open(filepath.Join(root, "architecture", "legacy-public-inventory.tsv"))
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("legacy public route inventory is required for public generation")
	}
	if err != nil {
		return fmt.Errorf("open legacy public route inventory: %w", err)
	}
	defer func() { _ = inventory.Close() }()
	// Pages that the former site published after the inventory was taken.
	additions, err := os.ReadFile(filepath.Join(root, "architecture", "legacy-public-additions.tsv"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read added legacy public routes: %w", err)
	}
	return model.UseLegacyPublicRoutes(io.MultiReader(inventory, strings.NewReader("\n"), bytes.NewReader(additions)))
}

func addBacklogView(views map[string][]byte, model *arcspec.Model, root, snapshotPath, asOf string) error {
	now, err := time.Parse(time.RFC3339, asOf)
	if snapshotPath == "" || err != nil {
		return errors.New("backlog generation requires --issue-snapshot and an RFC3339 --snapshot-as-of")
	}
	if !filepath.IsAbs(snapshotPath) {
		snapshotPath = filepath.Join(root, snapshotPath)
	}
	catalog := filepath.Join(root, "architecture", "backlog", "v1", "template-catalog.yaml")
	snapshot, err := arcspec.ReadIssueSnapshotFile(catalog, model, snapshotPath)
	if err != nil {
		return err
	}
	if snapshot.Repository != "robotelos/robotelos" {
		return errors.New("the public Robotelos backlog requires a reviewed robotelos/robotelos issue snapshot")
	}
	arcspec.AddBacklogLinks(views, model, snapshot)
	views["product/backlog.md"] = arcspec.RenderBacklogView(model, snapshot, snapshotIsStale(snapshot, now))
	return nil
}

func newLintCommand(rootDir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "lint",
		Short: "Validate the architecture metamodel, its templates and every wiki and source page",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			findings, err := arcspec.CheckMetamodel(architectureRoot)
			if err != nil {
				return err
			}
			for _, finding := range findings {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), finding); err != nil {
					return err
				}
			}
			if len(findings) > 0 {
				return fmt.Errorf("architecture metamodel check reported %d findings", len(findings))
			}
			model, err := arcspec.LoadModel(architectureRoot)
			if err != nil {
				return err
			}
			if err := model.Validate(); err != nil {
				return err
			}
			decisions, err := arcspec.CheckDecisionEntries(model, filepath.Join(*rootDir, "docs", "adr"))
			if err != nil {
				return err
			}
			for _, finding := range decisions {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), finding); err != nil {
					return err
				}
			}
			if len(decisions) > 0 {
				return fmt.Errorf("decision check reported %d findings", len(decisions))
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "validated %d architecture wiki and source entities\n", len(model.Entities))
			return err
		},
	}
}

func newInventoryCommand(rootDir, manifestPath *string) *cobra.Command {
	var sourceRepo, ref string
	var adaptationInputs []string
	cmd := &cobra.Command{
		Use:   "inventory",
		Short: "Regenerate the per-file import manifest from a pinned source Git tree",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(sourceRepo) == "" {
				return errors.New("--source is required")
			}
			manifestFile := resolveFromRoot(*rootDir, *manifestPath)
			var previous []arcspec.Entry
			file, err := os.Open(manifestFile)
			if err == nil {
				previous, err = arcspec.ReadManifest(file)
				_ = file.Close()
				if err != nil {
					return fmt.Errorf("read prior manifest: %w", err)
				}
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("open prior manifest: %w", err)
			}
			noteUpdates, err := parseAdaptationNotes(adaptationInputs)
			if err != nil {
				return err
			}
			entries, err := arcspec.GenerateManifest(cmd.Context(), sourceRepo, ref, *rootDir, previous, noteUpdates)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(manifestFile), 0o755); err != nil {
				return fmt.Errorf("create manifest directory: %w", err)
			}
			if err := writeManifestAtomic(manifestFile, entries); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "inventoried %d source entries at %s\n", len(entries), ref)
			return err
		},
	}
	cmd.Flags().StringVar(&sourceRepo, "source", "", "path to the pinned source Git repository")
	cmd.Flags().StringVar(&ref, "ref", "HEAD", "source commit or ref to inventory")
	cmd.Flags().StringArrayVar(&adaptationInputs, "adaptation-note", nil, "reviewed adaptation, or omission of a missing file, as source/path=explanation (repeatable)")
	return cmd
}

func parseAdaptationNotes(inputs []string) (map[string]string, error) {
	notes := make(map[string]string, len(inputs))
	for _, input := range inputs {
		path, note, ok := strings.Cut(input, "=")
		path = strings.TrimSpace(path)
		note = strings.TrimSpace(note)
		if !ok || path == "" || note == "" {
			return nil, fmt.Errorf("adaptation note must use source/path=explanation: %q", input)
		}
		if _, ok := notes[path]; ok {
			return nil, fmt.Errorf("duplicate adaptation note for %q", path)
		}
		notes[path] = note
	}
	return notes, nil
}

func resolveFromRoot(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func writeManifestAtomic(destination string, entries []arcspec.Entry) (err error) {
	dir := filepath.Dir(destination)
	temp, err := os.CreateTemp(dir, ".arc-import-manifest-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary manifest: %w", err)
	}
	tempPath := temp.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set temporary manifest mode: %w", err)
	}
	if err := arcspec.WriteManifest(temp, entries); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync temporary manifest: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary manifest: %w", err)
	}
	if err := os.Rename(tempPath, destination); err != nil {
		return fmt.Errorf("replace manifest: %w", err)
	}
	return nil
}

func writeHistoricalIDIndexAtomic(destination string, records []arcspec.HistoricalID) (err error) {
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create historical ID index directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".arc-history-index-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary historical ID index: %w", err)
	}
	tempPath := temp.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set temporary historical ID index mode: %w", err)
	}
	if err := arcspec.WriteHistoricalIDIndex(temp, records); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync temporary historical ID index: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary historical ID index: %w", err)
	}
	if err := os.Rename(tempPath, destination); err != nil {
		return fmt.Errorf("replace historical ID index: %w", err)
	}
	return nil
}

func main() {
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
