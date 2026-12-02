'use client';

import { FileText, Wrench } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { TabsList, TabsTrigger } from '~/components/ui/tabs';

import { QueryTabs } from '~/components/query-tabs';

interface McpTabsProps {
  activeTab: string;
}

export function McpTabs({ activeTab }: McpTabsProps) {
  const { t } = useTranslation('mcp');

  return (
    <QueryTabs
      value={activeTab}
      transformParams={(params, value) => {
        params.delete('page');
        if (value === 'servers') {
          params.delete('category');
          params.delete('server_id');
        }
        return params;
      }}
    >
      <TabsList className="grid w-full max-w-md grid-cols-2">
        <TabsTrigger value="servers" className="flex items-center gap-2">
          <FileText className="size-4" />
          {t('serversTab')}
        </TabsTrigger>
        <TabsTrigger value="tools" className="flex items-center gap-2">
          <Wrench className="size-4" />
          {t('toolsTab')}
        </TabsTrigger>
      </TabsList>
    </QueryTabs>
  );
}
