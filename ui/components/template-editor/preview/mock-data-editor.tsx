// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useEffect, useState } from 'react';

import { json } from '@codemirror/lang-json';
import { linter, type Diagnostic } from '@codemirror/lint';
import { githubDark, githubLight } from '@uiw/codemirror-theme-github';
import CodeMirror from '@uiw/react-codemirror';
import { AlertCircle } from 'lucide-react';
import { useTheme } from 'next-themes';
import { useTranslation } from 'react-i18next';

import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';

type MockDataEditorProps = {
  value: Record<string, unknown>;
  onChange: (value: Record<string, unknown>) => void;
};

const prettyPrint = (data: Record<string, unknown>) => JSON.stringify(data, null, 2);

/** Marks the spot of a JSON syntax error in the editor. */
const jsonSyntaxLinter = linter((view) => {
  const source = view.state.doc.toString();
  const found: Diagnostic[] = [];

  try {
    JSON.parse(source);
  } catch (err) {
    if (err instanceof SyntaxError) {
      // The engine names the offending offset in its message when it knows it.
      const offsetText = /position (\d+)/.exec(err.message)?.[1];
      const offset = offsetText ? parseInt(offsetText, 10) : 0;

      found.push({
        from: Math.max(0, offset - 1),
        to: Math.min(view.state.doc.length, offset + 1),
        severity: 'error',
        message: err.message,
      });
    }
  }

  return found;
});

/** JSON editor for the sample data of the template preview. */
export function MockDataEditor({ value, onChange }: MockDataEditorProps) {
  const { t } = useTranslation('common');
  const { theme, resolvedTheme } = useTheme();

  const [text, setText] = useState(() => prettyPrint(value));
  const [parseError, setParseError] = useState<string | null>(null);

  const dark = resolvedTheme === 'dark' || theme === 'dark';

  // Follow the value when the parent replaces it.
  useEffect(() => {
    setText(prettyPrint(value));
  }, [value]);

  const edit = (next: string) => {
    setText(next);

    try {
      const parsed = JSON.parse(next);
      setParseError(null);
      onChange(parsed);
    } catch (err) {
      setParseError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-sm font-medium">{t('templateEditor.tabs.mockData')}</CardTitle>
      </CardHeader>

      <CardContent>
        {parseError && (
          <div className="bg-destructive/10 text-destructive mb-3 flex items-start gap-2 rounded-md p-3 text-sm">
            <AlertCircle className="mt-0.5 h-4 w-4 flex-shrink-0" />
            <div>
              <p className="font-medium">{t('templateEditor.mockDataInvalid')}</p>
              <p className="mt-1 text-xs">{parseError}</p>
            </div>
          </div>
        )}

        <CodeMirror
          className="template-code-editor overflow-hidden rounded-md border"
          value={text}
          height="300px"
          theme={dark ? githubDark : githubLight}
          extensions={[json(), jsonSyntaxLinter]}
          onChange={edit}
        />
      </CardContent>
    </Card>
  );
}
