import type { ReactNode } from 'react';

import Link from 'next/link';

import { ArrowLeft } from 'lucide-react';

/**
 * The heading of one page of an agent (#1282). The agent's name is the page's
 * h1, in the agent's layout; each section names itself below it, with a way
 * back when it is a sub-page (a test case, a run) and its own actions.
 */
export function AgentSectionHeading(props: {
  title: ReactNode;
  description?: ReactNode;
  back?: { href: string; label: string };
  children?: ReactNode;
}) {
  return (
    <div
      data-test="agent-section-heading"
      className="flex flex-col gap-3 pt-5 pb-2 sm:flex-row sm:items-start sm:justify-between"
    >
      <div className="flex min-w-0 flex-col gap-1">
        {props.back ? (
          <Link
            href={props.back.href}
            className="text-muted-foreground hover:text-foreground inline-flex w-fit items-center gap-1 text-sm"
          >
            <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
            {props.back.label}
          </Link>
        ) : null}
        <h2 className="text-lg font-semibold tracking-tight">{props.title}</h2>
        {props.description ? (
          <p className="text-sm text-muted-foreground">{props.description}</p>
        ) : null}
      </div>
      {props.children ? (
        <div className="flex shrink-0 items-center gap-2">{props.children}</div>
      ) : null}
    </div>
  );
}
