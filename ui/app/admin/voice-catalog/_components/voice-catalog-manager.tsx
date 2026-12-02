'use client';

import { useEffect, useMemo, useRef, useState, useTransition } from 'react';

import { PauseIcon, PlayIcon, RefreshCwIcon } from 'lucide-react';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';
import { Checkbox } from '~/components/ui/checkbox';
import { Input } from '~/components/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { toast } from 'sonner';
import { Switch } from '~/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '~/components/ui/table';

import type { VoiceCatalogEntry } from '~/lib/voice/voice-catalog';
import { matchesLanguage } from '~/lib/voice/voice-catalog';
import { VOICE_TARGET_LANGUAGES } from '~/lib/voice/target-languages';

import { setVoiceCuratedAction, syncVoiceCatalogAction } from '../actions';

const ANY = 'any';

function labelOf(labels: VoiceCatalogEntry['labels'], key: string) {
  const value = labels?.[key];
  return typeof value === 'string' ? value : null;
}

function PreviewButton({ url }: { url: string | null }) {
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const [playing, setPlaying] = useState(false);

  // Without this, a preview keeps playing after its row disappears — which it
  // does as soon as the admin narrows a filter — with no control left to stop
  // it. The ref is a plain Audio element, so React unmounting the row does not
  // touch it.
  useEffect(
    () => () => {
      audioRef.current?.pause();
      audioRef.current = null;
    },
    [],
  );

  if (!url) {
    return <span className="text-muted-foreground text-xs">—</span>;
  }

  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={playing ? 'Stop preview' : 'Play preview'}
      onClick={() => {
        if (!audioRef.current) {
          audioRef.current = new Audio(url);
          audioRef.current.addEventListener('ended', () => setPlaying(false));
        }

        if (playing) {
          audioRef.current.pause();
          audioRef.current.currentTime = 0;
          setPlaying(false);
          return;
        }

        void audioRef.current.play().then(
          () => setPlaying(true),
          () => toast.error('Could not play this preview.'),
        );
      }}
    >
      {playing ? (
        <PauseIcon className="size-4" />
      ) : (
        <PlayIcon className="size-4" />
      )}
    </Button>
  );
}

export function VoiceCatalogManager(props: {
  voices: readonly VoiceCatalogEntry[];
  providers: readonly string[];
  lastSyncedAt: string | null;
  syncEndpoint: string;
}) {
  const [provider, setProvider] = useState(ANY);
  const [language, setLanguage] = useState(ANY);
  const [search, setSearch] = useState('');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [isPending, startTransition] = useTransition();

  const visible = useMemo(() => {
    const needle = search.trim().toLowerCase();

    return props.voices.filter((voice) => {
      if (provider !== ANY && voice.provider !== provider) return false;

      // Same rule as the workspace picker, from the same function: an empty
      // language list is a wildcard, and region subtags compare on the base
      // language. Two copies of that rule would eventually disagree.
      if (language !== ANY && !matchesLanguage(voice, language)) {
        return false;
      }

      if (needle && !voice.displayName.toLowerCase().includes(needle)) {
        return false;
      }

      return true;
    });
  }, [props.voices, provider, language, search]);

  const selectedVisible = visible.filter((voice) => selected.has(voice.id));

  function applyCuration(isCurated: boolean) {
    const voiceIds = selectedVisible.map((voice) => voice.id);

    if (voiceIds.length === 0) return;

    startTransition(async () => {
      try {
        await setVoiceCuratedAction({ voiceIds, isCurated });
        setSelected(new Set());
        toast.success(
          isCurated
            ? `Approved ${voiceIds.length} voice(s).`
            : `Removed approval from ${voiceIds.length} voice(s).`,
        );
      } catch (error) {
        // A stale tab after a deploy is refused by Next before any of our code
        // runs, so there is no server log to consult and the fix — reload — is
        // not guessable from "Could not update curation".
        toast.error(error instanceof Error ? error.message : 'Could not update curation.');
      }
    });
  }

  function runSync() {
    startTransition(async () => {
      try {
        const result = await syncVoiceCatalogAction();
        if (!result.success) {
          toast.error(result.message, { duration: 20_000 });
          return;
        }
        toast.success(`Synced ${result.seen} voice(s). ${result.withdrawn} unavailable voice(s) withdrawn.`);
      } catch (error) {
        toast.error(error instanceof Error ? error.message : 'Provider sync failed. The catalog was left unchanged.');
      }
    });
  }

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle>Provider sync</CardTitle>
          <CardDescription>
            {props.lastSyncedAt
              ? `Last synced ${new Date(props.lastSyncedAt).toLocaleString()}.`
              : 'Never synced.'}{' '}
            A sync never approves or un-approves a voice — curation is a
            separate, human decision. A failed sync leaves the catalog
            unchanged.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-wrap items-center gap-3">
          <Button type="button" onClick={runSync} disabled={isPending}>
            <RefreshCwIcon className="mr-2 size-4" />
            Sync now
          </Button>
          <p className="text-muted-foreground text-xs">The public provider voice list is fetched server-side. Only approved voices appear in workspace pickers.</p>
          {props.syncEndpoint ? (
            <p className="text-muted-foreground text-xs">
              Sync endpoint: <code data-test="voice-sync-endpoint">{props.syncEndpoint}</code>
            </p>
          ) : null}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Voices</CardTitle>
          <CardDescription>
            Only approved voices can be selected by a workspace. Approval is
            platform-wide: every tenant sees the same approved set.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-end gap-3">
            <div className="w-[200px]">
              <Input
                placeholder="Search by name"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
            </div>

            <Select value={provider} onValueChange={setProvider}>
              <SelectTrigger className="w-[180px]" aria-label="Provider">
                <SelectValue placeholder="Provider" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ANY}>All providers</SelectItem>
                {props.providers.map((item) => (
                  <SelectItem key={item} value={item}>
                    {item}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            <Select value={language} onValueChange={setLanguage}>
              <SelectTrigger className="w-[200px]" aria-label="Language">
                <SelectValue placeholder="Language" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ANY}>All languages</SelectItem>
                {VOICE_TARGET_LANGUAGES.map((item) => (
                  <SelectItem key={item.tag} value={item.tag}>
                    {item.endonym} ({item.tag})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={isPending || selectedVisible.length === 0}
                onClick={() => applyCuration(true)}
              >
                Approve selected ({selectedVisible.length})
              </Button>
              <Button
                type="button"
                variant="ghost"
                disabled={isPending || selectedVisible.length === 0}
                onClick={() => applyCuration(false)}
              >
                Remove approval
              </Button>
            </div>
          </div>

          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-[40px]">
                  <Checkbox
                    aria-label="Select all visible"
                    checked={
                      visible.length > 0 &&
                      selectedVisible.length === visible.length
                    }
                    onCheckedChange={(checked) =>
                      setSelected(
                        checked === true
                          ? new Set(visible.map((voice) => voice.id))
                          : new Set(),
                      )
                    }
                  />
                </TableHead>
                <TableHead>Voice</TableHead>
                <TableHead>Provider</TableHead>
                <TableHead>Languages</TableHead>
                <TableHead>Labels</TableHead>
                <TableHead>Preview</TableHead>
                <TableHead>Approved</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {visible.length === 0 ? (
                <TableRow>
                  <TableCell
                    colSpan={7}
                    className="text-muted-foreground py-8 text-center text-sm"
                  >
                    {props.voices.length === 0
                      ? 'The catalog is empty. Run a sync to pull voices from the provider.'
                      : 'No voices match these filters.'}
                  </TableCell>
                </TableRow>
              ) : (
                visible.map((voice) => (
                  <TableRow key={voice.id}>
                    <TableCell>
                      <Checkbox
                        aria-label={`Select ${voice.displayName}`}
                        checked={selected.has(voice.id)}
                        onCheckedChange={(checked) => setSelected((current) => {
                          const next = new Set(current);
                          if (checked === true) next.add(voice.id);
                          else next.delete(voice.id);
                          return next;
                        })}
                      />
                    </TableCell>
                    <TableCell className="font-medium">
                      <div className="flex items-center gap-2">
                        {voice.displayName}
                        {!voice.isAvailable ? (
                          // Provider state, not admin state: there is
                          // deliberately no control to undo this.
                          <Badge variant="outline">withdrawn</Badge>
                        ) : null}
                      </div>
                      <div className="text-muted-foreground font-mono text-xs">
                        {voice.providerVoiceId}
                      </div>
                    </TableCell>
                    <TableCell>{voice.provider}</TableCell>
                    <TableCell>
                      {voice.languages.length === 0 ? (
                        <span className="text-muted-foreground text-xs">
                          any
                        </span>
                      ) : (
                        <div className="flex flex-wrap gap-1">
                          {voice.languages.map((tag) => (
                            <Badge key={tag} variant="secondary">
                              {tag}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="text-muted-foreground text-xs">
                      {[
                        labelOf(voice.labels, 'gender'),
                        labelOf(voice.labels, 'accent'),
                        labelOf(voice.labels, 'age'),
                      ]
                        .filter(Boolean)
                        .join(' · ') || '—'}
                    </TableCell>
                    <TableCell>
                      <PreviewButton url={voice.previewUrl} />
                    </TableCell>
                    <TableCell>
                      <Switch
                        aria-label={`Approve ${voice.displayName}`}
                        checked={voice.isCurated}
                        disabled={isPending || !voice.isAvailable}
                        onCheckedChange={(checked) =>
                          startTransition(async () => {
                            try {
                              await setVoiceCuratedAction({
                                voiceIds: [voice.id],
                                isCurated: checked,
                              });
                            } catch {
                              toast.error('Could not update curation.');
                            }
                          })
                        }
                      />
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
