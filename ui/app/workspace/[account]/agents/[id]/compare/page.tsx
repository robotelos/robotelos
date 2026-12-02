import { redirectToAgentPage } from '../_lib/server/redirect-to-agent-page';

/** Moved to Evaluate › Compare (#1282). */
export default function LegacyAgentComparePage(props: {
  params: Promise<Record<string, string>>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  return redirectToAgentPage(props, 'compare');
}
