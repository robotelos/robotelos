'use client';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import { ArrowLeft } from 'lucide-react';

import { Button } from '~/components/ui/button';

import { resolveRouteHref } from '~/lib/utils/resolve-route-href';

interface PageBackButtonProps {
  href: string;
}

export function PageBackButton({ href }: PageBackButtonProps) {
  const params = useParams<Record<string, string | string[]>>();
  const router = useRouter();
  const resolvedHref = resolveRouteHref(href, params);

  const handleBack = (e: React.MouseEvent) => {
    e.preventDefault();
    if (typeof window !== 'undefined' && window.history.length > 2) {
      router.back();
    } else {
      router.push(resolvedHref);
    }
  };

  return (
    <Link href={resolvedHref} onClick={handleBack}>
      <Button variant="ghost" size="sm" className="hover:bg-accent h-7 w-7 p-0">
        <ArrowLeft className="h-4 w-4" />
        <span className="sr-only">Go back</span>
      </Button>
    </Link>
  );
}
