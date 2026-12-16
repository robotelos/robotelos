'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Button } from '~/components/ui/button';
import { cn } from '~/lib/utils';

import { buildTree, commandOf, type A2Node, type SurfaceCommand } from '~/lib/robocop/a2ui';
import type { SurfaceView } from '~/lib/robocop/projection';

// Draws a surface the server sent: the widget of a question (a Card, Column and Row of Text and Button), or, when the
// surface is only its fallback text, that text. A button does what its action says only if the action is an answer to an
// obligation (commandOf); there is no other action.

type Props = { surface: SurfaceView; disabled?: boolean; onCommand: (command: SurfaceCommand) => void };

export function Surface({ surface, disabled, onCommand }: Props) {
  const tree = surface.format.startsWith('a2ui') ? buildTree(surface.messages) : null;
  return (
    <div data-testid="surface" data-surface-id={surface.id} data-format={tree ? 'a2ui' : 'text'} className="max-w-md">
      {tree ? (
        <Node node={tree} disabled={disabled} onCommand={onCommand} />
      ) : (
        <p className="text-muted-foreground rounded-lg border px-3 py-2 text-sm whitespace-pre-wrap">{surface.fallback}</p>
      )}
    </div>
  );
}

function Node({ node, disabled, onCommand }: { node: A2Node; disabled?: boolean; onCommand: (c: SurfaceCommand) => void }) {
  const kids = node.children.map((c) => <Node key={c.id} node={c} disabled={disabled} onCommand={onCommand} />);
  switch (node.component) {
    case 'Card':
      return <div className="bg-card rounded-lg border p-3 shadow-xs">{kids}</div>;
    case 'Column':
      return <div className="flex flex-col gap-2">{kids}</div>;
    case 'Row':
      return <div className="flex flex-wrap gap-2">{kids}</div>;
    case 'Text':
      return <p className={cn('text-sm', node.variant === 'caption' && 'text-muted-foreground text-xs')}>{node.text}</p>;
    case 'Button': {
      const command = commandOf(node.action);
      return (
        <Button
          type="button"
          size="sm"
          data-testid="surface-button"
          variant={node.variant === 'destructive' ? 'destructive' : node.variant === 'default' || node.variant === 'primary' ? 'default' : 'outline'}
          disabled={disabled || !command}
          onClick={() => command && onCommand(command)}
        >
          {node.children.map((c) => c.text).filter(Boolean).join(' ')}
        </Button>
      );
    }
    default:
      return <>{node.text ? <p className="text-sm">{node.text}</p> : null}{kids}</>; // a component of a catalog this page does not know shows its text
  }
}
