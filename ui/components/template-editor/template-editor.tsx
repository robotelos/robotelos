'use client';

import { useMemo, useState } from 'react';

import { tooltips } from '@codemirror/view';
import { githubDark, githubLight } from '@uiw/codemirror-theme-github';
import CodeMirror from '@uiw/react-codemirror';
import { Maximize2, Minimize2 } from 'lucide-react';
import { useTheme } from 'next-themes';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '~/components/ui/tabs';

import {
  createToolMentionCompletionSource,
  handlebarsAutocomplete,
  handlebarsHighlight,
  handlebarsLinter,
  markdownHandlebars,
} from './extensions';
import { MockDataEditor } from './preview/mock-data-editor';
import { TemplatePreview } from './preview/template-preview';
import { TemplateEditorProps } from './types';
import { generateMockData } from './utils/mastra-variables';

const TEMPLATE_EXAMPLES = [
  {
    key: 'greeting',
    code: `{{!-- Personalized greeting --}}
Hello {{request.userId}}! Welcome back.`,
  },
  {
    key: 'conditional',
    code: `{{#if (eq request.channelId "whatsapp")}}
Keep responses short.
{{else}}
Provide detailed answers.
{{/if}}`,
  },
  {
    key: 'loop',
    code: `{{#each request.metadata}}
- {{@key}}: {{this}}
{{/each}}`,
  },
];

const HELPER_REFERENCE = [
  {
    key: 'eq',
    name: 'eq',
    example: `{{#if (eq request.channelId "web")}}
  Web channel
{{/if}}`,
  },
  {
    key: 'ne',
    name: 'ne',
    example: `{{#if (ne request.environmentName "prod")}}
  Non-production env
{{/if}}`,
  },
  {
    key: 'gt',
    name: 'gt',
    example: `{{#if (gt request.metadata.sessionCount 3)}}
  High activity user
{{/if}}`,
  },
  {
    key: 'lt',
    name: 'lt',
    example: `{{#if (lt request.metadata.sessionCount 1)}}
  First session
{{/if}}`,
  },
  {
    key: 'and',
    name: 'and',
    example: `{{#if (and request.userId request.threadId)}}
  Known user in existing thread
{{/if}}`,
  },
  {
    key: 'or',
    name: 'or',
    example: `{{#if (or (eq request.channelId "app") (eq request.channelId "web"))}}
  Rich formatting allowed
{{/if}}`,
  },
  {
    key: 'not',
    name: 'not',
    example: `{{#if (not request.threadId)}}
  Start a new conversation summary
{{/if}}`,
  },
  {
    key: 'includes',
    name: 'includes',
    example: `{{#if (includes request.allowedChannels "ivr")}}
  Use concise spoken responses
{{/if}}`,
  },
  {
    key: 'startsWith',
    name: 'startsWith',
    example: `{{#if (startsWith request.channelId "web")}}
  Apply web tone
{{/if}}`,
  },
  {
    key: 'endsWith',
    name: 'endsWith',
    example: `{{#if (endsWith request.channelId "ivr")}}
  Keep responses phonetic
{{/if}}`,
  },
  {
    key: 'default',
    name: 'default',
    example: `Preferred locale: {{default request.metadata.locale "en-US"}}`,
  },
  {
    key: 'join',
    name: 'join',
    example: `Tags: {{join request.metadata.tags ", "}}`,
  },
  {
    key: 'upper',
    name: 'upper',
    example: `{{upper request.environmentName}} mode engaged`,
  },
  {
    key: 'lower',
    name: 'lower',
    example: `Channel: {{lower request.channelId}}`,
  },
  {
    key: 'capitalize',
    name: 'capitalize',
    example: `Environment: {{capitalize request.environmentName}}`,
  },
  {
    key: 'formatDate',
    name: 'formatDate',
    example: `Session started {{formatDate request.metadata.sessionStart "datetime"}}`,
  },
  {
    key: 'formatRelative',
    name: 'formatRelative',
    example: `Last activity {{formatRelative request.metadata.sessionStart}}`,
  },
];

export function TemplateEditor({
  value,
  onChange,
  variables,
  autocompleteVariables,
  availableTools,
  mockData: externalMockData,
  onMockDataChange,
  showPreview = true,
  showMockDataEditor = true,
  height = '400px',
  placeholder = 'Enter template code...',
  onValidationError: _onValidationError,
}: TemplateEditorProps) {
  const { t } = useTranslation('common');
  const { theme, resolvedTheme } = useTheme();
  const [activeTab, setActiveTab] = useState<'edit' | 'preview' | 'mockData'>(
    'edit',
  );
  const [showHelp, setShowHelp] = useState(false);
  const [isFullscreen, setIsFullscreen] = useState(false);

  // Determine if dark mode is active
  const isDark = resolvedTheme === 'dark' || theme === 'dark';

  // Generate default mock data from variables if not provided
  const defaultMockData = useMemo(
    () => generateMockData(variables),
    [variables],
  );
  const [internalMockData, setInternalMockData] = useState<
    Record<string, unknown>
  >(externalMockData || defaultMockData);

  const mockData = externalMockData || internalMockData;

  const handleMockDataChange = (newData: Record<string, unknown>) => {
    if (onMockDataChange) {
      onMockDataChange(newData);
    } else {
      setInternalMockData(newData);
    }
  };

  const completionVariables = autocompleteVariables ?? variables;

  // CodeMirror extensions
  const extensions = useMemo(() => {
    const extraSources =
      availableTools && availableTools.length > 0
        ? [createToolMentionCompletionSource(availableTools)]
        : [];

    return [
      tooltips({
        parent: typeof document === 'undefined' ? undefined : document.body,
      }),
      markdownHandlebars(),
      handlebarsHighlight(),
      handlebarsAutocomplete(completionVariables, extraSources),
      handlebarsLinter(variables),
    ];
  }, [completionVariables, variables, availableTools]);

  return (
    <div
      className={
        isFullscreen
          ? 'bg-background fixed inset-0 z-50 overflow-auto p-6'
          : 'w-full'
      }
    >
      <Tabs
        value={activeTab}
        onValueChange={(v) => {
          if (v === 'edit' || v === 'preview' || v === 'mockData') {
            setActiveTab(v);
          }
        }}
      >
        <div className="mb-2 flex items-center justify-between">
          <TabsList>
            <TabsTrigger value="edit">
              {t('templateEditor.tabs.edit')}
            </TabsTrigger>
            {showPreview && (
              <TabsTrigger value="preview">
                {t('templateEditor.tabs.preview')}
              </TabsTrigger>
            )}
            {showMockDataEditor && (
              <TabsTrigger value="mockData">
                {t('templateEditor.tabs.mockData')}
              </TabsTrigger>
            )}
          </TabsList>

          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setIsFullscreen(!isFullscreen)}
            className="h-8"
          >
            {isFullscreen ? (
              <>
                <Minimize2 className="mr-2 h-4 w-4" />
                {t('templateEditor.exitFullscreen')}
              </>
            ) : (
              <>
                <Maximize2 className="mr-2 h-4 w-4" />
                {t('templateEditor.fullscreen')}
              </>
            )}
          </Button>
        </div>

        <TabsContent value="edit" className="mt-0">
          <div className="rounded-md border">
            <CodeMirror
              value={value}
              height={isFullscreen ? 'calc(100vh - 200px)' : height}
              extensions={extensions}
              basicSetup={{ autocompletion: false }}
              onChange={onChange}
              placeholder={placeholder}
              theme={isDark ? githubDark : githubLight}
              className="template-code-editor text-sm"
            />
          </div>
          <div className="text-muted-foreground mt-2 text-xs">
            Type{' '}
            <kbd className="bg-muted rounded px-1.5 py-0.5 text-xs font-semibold">
              {'{{'}
            </kbd>{' '}
            for variables and Handlebars helpers (
            <kbd className="bg-muted rounded px-1.5 py-0.5 text-xs font-semibold">
              {'{{#'}
            </kbd>{' '}
            for blocks). Use ↑↓ to navigate, Enter to select.
          </div>

          <div className="mt-4 space-y-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setShowHelp((prev) => !prev)}
              className="h-8"
            >
              {showHelp
                ? t('templateEditor.help.hide')
                : t('templateEditor.help.show')}
            </Button>

            {showHelp && (
              <div className="bg-muted/30 space-y-3 rounded-lg border border-dashed p-4 text-sm">
                <div>
                  <h4 className="text-sm font-semibold">
                    {t('templateEditor.help.title')}
                  </h4>
                  <p className="text-muted-foreground mt-1 text-xs">
                    {t('templateEditor.help.description')}
                  </p>
                </div>

                <div>
                  <h5 className="text-muted-foreground text-xs font-semibold uppercase">
                    {t('templateEditor.help.basicsTitle')}
                  </h5>
                  <ul className="mt-1 list-disc space-y-1 pl-4">
                    {['variables', 'conditions', 'loops', 'helpers'].map(
                      (key) => (
                        <li key={key}>
                          {t(`templateEditor.help.basics.${key}`)}
                        </li>
                      ),
                    )}
                  </ul>
                </div>

                <div>
                  <h5 className="text-muted-foreground text-xs font-semibold uppercase">
                    {t('templateEditor.help.shortcutsTitle')}
                  </h5>
                  <ul className="mt-1 list-disc space-y-1 pl-4">
                    {['autocomplete', 'dot', 'block', 'preview'].map((key) => (
                      <li key={key}>
                        {t(`templateEditor.help.shortcuts.${key}`)}
                      </li>
                    ))}
                  </ul>
                </div>

                <div>
                  <h5 className="text-muted-foreground text-xs font-semibold uppercase">
                    {t('templateEditor.help.tipsTitle')}
                  </h5>
                  <ul className="mt-1 list-disc space-y-1 pl-4">
                    {['mockData', 'errors'].map((key) => (
                      <li key={key}>{t(`templateEditor.help.tips.${key}`)}</li>
                    ))}
                  </ul>
                </div>

                <div>
                  <h5 className="text-muted-foreground text-xs font-semibold uppercase">
                    {t('templateEditor.help.examplesTitle')}
                  </h5>
                  <div className="mt-2 space-y-2">
                    {TEMPLATE_EXAMPLES.map((example) => (
                      <pre
                        key={example.key}
                        className="bg-background/80 rounded-md border p-3 font-mono text-[11px] whitespace-pre-wrap"
                      >
                        {example.code}
                      </pre>
                    ))}
                  </div>
                </div>

                <div>
                  <h5 className="text-muted-foreground text-xs font-semibold uppercase">
                    {t('templateEditor.help.helpersTitle')}
                  </h5>
                  <p className="text-muted-foreground mt-1 text-xs">
                    {t('templateEditor.help.helpersDescription')}
                  </p>
                  <div className="mt-2 space-y-3">
                    {HELPER_REFERENCE.map((helper) => (
                      <div
                        key={helper.key}
                        className="space-y-1 rounded-md border p-3"
                      >
                        <div className="text-xs font-semibold tracking-wide uppercase">
                          {helper.name}
                        </div>
                        <p className="text-muted-foreground text-xs">
                          {t(`templateEditor.help.helpers.${helper.key}`)}
                        </p>
                        <pre className="bg-background/80 rounded p-2 font-mono text-[11px] whitespace-pre-wrap">
                          {helper.example}
                        </pre>
                      </div>
                    ))}
                  </div>
                </div>
              </div>
            )}
          </div>
        </TabsContent>

        {showPreview && (
          <TabsContent value="preview" className="mt-0">
            <TemplatePreview template={value} mockData={mockData} />
          </TabsContent>
        )}

        {showMockDataEditor && (
          <TabsContent value="mockData" className="mt-0">
            <MockDataEditor value={mockData} onChange={handleMockDataChange} />
          </TabsContent>
        )}
      </Tabs>
    </div>
  );
}
