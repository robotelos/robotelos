import { listStateFor } from '~/components/list-state';

/** The URL parameters the mock users list's filters write (#1860). */
export const MOCK_USERS_FILTER_PARAM_KEYS: readonly string[] = ['query'];

/** What the mock users page shows below its header (#1860). */
export const mockUsersListState = listStateFor(MOCK_USERS_FILTER_PARAM_KEYS);
