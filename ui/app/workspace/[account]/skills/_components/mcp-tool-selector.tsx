'use client';

import { useId, useState } from 'react';

import { Check, ChevronsUpDown, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Checkbox } from '~/components/ui/checkbox';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '~/components/ui/command';
import { Label } from '~/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '~/components/ui/popover';
import { cn } from '~/lib/utils';

/** A server that offers tools, as the Control API describes it. */
export interface McpSelectorServer {
  id: string;
  name: string;
  title?: string | null;
  description?: string | null;
}

/** A tool a skill may allow: the id is the tool, not a version of it. */
export interface McpSelectorTool {
  id: string;
  name: string;
  title?: string | null;
  description?: string | null;
  serverId: string;
  /** The server was archived since the skill allowed this tool: it stays selected until it is removed. */
  archived?: boolean;
}

type McpServer = McpSelectorServer;
type McpTool = McpSelectorTool;

interface McpToolSelectorProps {
  servers: McpServer[];
  tools: McpTool[];
  selectedToolIds: string[];
  onToolsChange: (toolIds: string[]) => void;
}

export function McpToolSelector({
  servers,
  tools,
  selectedToolIds,
  onToolsChange,
}: McpToolSelectorProps) {
  const { t } = useTranslation('skills');
  const serverListId = useId();
  const [selectedServerId, setSelectedServerId] = useState<string | null>(null);
  const [serverOpen, setServerOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');

  // Filter tools by selected server
  const filteredTools = tools.filter((tool) => {
    if (selectedServerId && tool.serverId !== selectedServerId) {
      return false;
    }
    if (searchQuery) {
      const query = searchQuery.toLowerCase();
      return (
        tool.name.toLowerCase().includes(query) ||
        tool.title?.toLowerCase().includes(query) ||
        tool.description?.toLowerCase().includes(query)
      );
    }
    return true;
  });

  // Get selected server name
  const selectedServer = servers.find((s) => s.id === selectedServerId);

  const toolSelectionKey = (tool: McpTool) => tool.id;

  // Handle tool selection toggle
  const handleToolToggle = (selectionKey: string) => {
    const newSelection = selectedToolIds.includes(selectionKey)
      ? selectedToolIds.filter((id) => id !== selectionKey)
      : [...selectedToolIds, selectionKey];
    onToolsChange(newSelection);
  };

  // Handle select all for current server
  const handleSelectAll = () => {
    const currentServerToolKeys = filteredTools.map(toolSelectionKey);
    const otherToolIds = selectedToolIds.filter(
      (id) => !currentServerToolKeys.includes(id),
    );
    onToolsChange([...otherToolIds, ...currentServerToolKeys]);
  };

  // Handle deselect all for current server
  const handleDeselectAll = () => {
    const currentServerToolKeys = filteredTools.map(toolSelectionKey);
    const newSelection = selectedToolIds.filter(
      (id) => !currentServerToolKeys.includes(id),
    );
    onToolsChange(newSelection);
  };

  // Check if all current tools are selected
  const allCurrentSelected =
    filteredTools.length > 0 &&
    filteredTools.every((tool) =>
      selectedToolIds.includes(toolSelectionKey(tool)),
    );

  if (servers.length === 0) {
    return (
      <div className="text-muted-foreground rounded-md border border-dashed p-4 text-sm">
        {t('noServersAvailable', {
          defaultValue:
            'No MCP servers available. Please connect an MCP server first.',
        })}
      </div>
    );
  }

  return (
    <div className="space-y-4">
      {/* Server Selector */}
      <div>
        <Label className="mb-2 block">
          {t('selectServer', { defaultValue: 'Select MCP Server' })}
        </Label>
        <Popover open={serverOpen} onOpenChange={setServerOpen}>
          <PopoverTrigger asChild>
            <Button
              variant="outline"
              role="combobox"
              aria-expanded={serverOpen}
              aria-controls={serverListId}
              className="w-full justify-between"
            >
              {selectedServer
                ? selectedServer.title || selectedServer.name
                : t('selectServerPlaceholder', {
                    defaultValue: 'Select a server...',
                  })}
              <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
            </Button>
          </PopoverTrigger>
          <PopoverContent id={serverListId} className="w-full p-0">
            <Command>
              <CommandInput
                placeholder={t('searchServers', {
                  defaultValue: 'Search servers...',
                })}
              />
              <CommandList>
                <CommandEmpty>
                  {t('noServerFound', { defaultValue: 'No server found.' })}
                </CommandEmpty>
                <CommandGroup>
                  <CommandItem
                    value="all"
                    onSelect={() => {
                      setSelectedServerId(null);
                      setServerOpen(false);
                    }}
                  >
                    <Check
                      className={cn(
                        'mr-2 h-4 w-4',
                        selectedServerId === null ? 'opacity-100' : 'opacity-0',
                      )}
                    />
                    {t('allServers', { defaultValue: 'All Servers' })}
                  </CommandItem>
                  {servers.map((server) => (
                    <CommandItem
                      key={server.id}
                      value={server.id}
                      onSelect={(currentValue) => {
                        setSelectedServerId(
                          currentValue === selectedServerId
                            ? null
                            : currentValue,
                        );
                        setServerOpen(false);
                      }}
                    >
                      <Check
                        className={cn(
                          'mr-2 h-4 w-4',
                          selectedServerId === server.id
                            ? 'opacity-100'
                            : 'opacity-0',
                        )}
                      />
                      <div className="flex flex-col">
                        <span>{server.title || server.name}</span>
                        {server.description && (
                          <span className="text-xs text-muted-foreground">
                            {server.description}
                          </span>
                        )}
                      </div>
                    </CommandItem>
                  ))}
                </CommandGroup>
              </CommandList>
            </Command>
          </PopoverContent>
        </Popover>
      </div>

      {/* Search Tools */}
      <div className="relative">
        <Search className="text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" />
        <input
          type="text"
          placeholder={t('searchTools', { defaultValue: 'Search tools...' })}
          value={searchQuery}
          onChange={(e) => setSearchQuery(e.target.value)}
          className="w-full rounded-md border py-2 pr-4 pl-9 text-sm"
        />
      </div>

      {/* Bulk Actions */}
      {filteredTools.length > 0 && (
        <div className="flex gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={handleSelectAll}
            disabled={allCurrentSelected}
          >
            {t('selectAll', { defaultValue: 'Select All' })}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={handleDeselectAll}
            disabled={selectedToolIds.length === 0}
          >
            {t('deselectAll', { defaultValue: 'Deselect All' })}
          </Button>
        </div>
      )}

      {/* Tools List */}
      <div className="rounded-md border">
        {filteredTools.length === 0 ? (
          <div className="text-muted-foreground p-4 text-center text-sm">
            {t('noToolsAvailable', {
              defaultValue: 'No tools available for this server.',
            })}
          </div>
        ) : (
          <div className="divide-y">
            {filteredTools.map((tool) => {
              const server = servers.find((s) => s.id === tool.serverId);
              const selKey = toolSelectionKey(tool);
              const isSelected = selectedToolIds.includes(selKey);

              return (
                <div key={tool.id} className="hover:bg-muted/50 p-3">
                  <div className="flex items-start gap-3">
                    <Checkbox
                      checked={isSelected}
                      onCheckedChange={() => handleToolToggle(selKey)}
                    />
                    <div
                      className="min-w-0 flex-1 cursor-pointer"
                      onClick={() => handleToolToggle(selKey)}
                    >
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-medium">
                          {tool.title || tool.name}
                        </span>
                        {server && (
                          <span className="text-muted-foreground bg-muted rounded px-2 py-0.5 text-xs">
                            {server.title || server.name}
                          </span>
                        )}
                        {tool.archived && (
                          <span className="text-destructive text-xs">
                            {t('serverArchivedTool', {
                              defaultValue: 'server disconnected',
                            })}
                          </span>
                        )}
                      </div>
                      {tool.description && (
                        <p className="text-muted-foreground mt-1 line-clamp-2 text-xs">
                          {tool.description}
                        </p>
                      )}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Selection Summary */}
      {selectedToolIds.length > 0 && (
        <div className="text-sm text-muted-foreground">
          {t('toolsSelected', {
            defaultValue: '{{count}} tool(s) selected',
            count: selectedToolIds.length,
          })}
        </div>
      )}
    </div>
  );
}
