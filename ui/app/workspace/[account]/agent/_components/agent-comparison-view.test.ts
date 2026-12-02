import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const viewSource = readFileSync(
  fileURLToPath(new URL('./agent-comparison-view.tsx', import.meta.url)),
  'utf8',
);

describe('AgentComparisonView prompt diffs', () => {
  it('renders prompt version updates as modified content diffs', () => {
    expect(viewSource).toContain('diff.prompts.modified');
    expect(viewSource).toContain('TextDiffViewer');
    expect(viewSource).toContain('oldText={change.old.content ??');
    expect(viewSource).toContain('newText={change.new.content ??');
    expect(viewSource).toContain(
      'v${change.old.version} → v${change.new.version}',
    );
  });

  it('renders only changed dependency sections and includes MCP tools', () => {
    expect(viewSource).toContain('const skillsHaveChanges');
    expect(viewSource).toContain('{skillsHaveChanges &&');
    expect(viewSource).toContain('{resourcesHaveChanges &&');
    expect(viewSource).toContain('{subagentsHaveChanges &&');
    expect(viewSource).toContain('const toolsHaveChanges');
    expect(viewSource).toContain('{toolsHaveChanges &&');
    expect(viewSource).toContain('MCP Tools');
    expect(viewSource).toContain('withoutUnchanged(diff.skills)');
  });

  it('renders guardrail configuration changes as readable summaries', () => {
    expect(viewSource).toContain("entry.key === 'guardrails_config'");
    expect(viewSource).toContain('GuardrailsConfigurationChange');
    expect(viewSource).toContain('Runtime safety policy changed');
    expect(viewSource).toContain('Runtime profile default');
    expect(viewSource).toContain('Where this came from');
    expect(viewSource).toContain(
      'These guardrails were generated from ${profileText} defaults',
    );
    expect(viewSource).toContain('const [, profile] = rule.id.split');
  });
});
