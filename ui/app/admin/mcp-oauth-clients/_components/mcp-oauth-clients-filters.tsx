import { OAuthClientsFilters } from '~/components/oauth-clients/oauth-clients-filters';

export function McpOAuthClientsFilters() {
  return (
    <OAuthClientsFilters
      statusOptions={[
        { value: 'pending', label: 'Pending review' },
        { value: 'trusted', label: 'Trusted' },
        { value: 'blocked', label: 'Blocked' },
      ]}
      searchPlaceholder="Search name, client ID, or redirect URI..."
    />
  );
}