import { listStateFor } from '~/components/list-state';

/** The URL parameters the personalities list's filters write (#1860). */
export const PERSONALITIES_FILTER_PARAM_KEYS: readonly string[] = ['query'];

/** What the personalities page shows below its header (#1860). */
export const personalitiesListState = listStateFor(
  PERSONALITIES_FILTER_PARAM_KEYS,
);
