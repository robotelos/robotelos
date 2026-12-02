import Link from 'next/link';

import { cn } from '~/lib/utils';

function LogoMark({ className }: { className?: string }) {
  return (
    <span aria-hidden="true" className={cn('appLogoMark relative inline-flex h-9 w-9 shrink-0', className)}>
      <img className="block h-full w-full dark:hidden" src="/brand/logo-symbol-light.svg" alt="" />
      <img className="hidden h-full w-full dark:block" src="/brand/logo-symbol-dark.svg" alt="" />
    </span>
  );
}

function LogoImage({
  className,
  textClassName,
  text = 'robotelos',
  showText = true,
}: {
  className?: string;
  textClassName?: string;
  text?: string;
  showText?: boolean;
}) {
  return (
    <span className={cn('inline-flex items-center', className)}>
      {showText ? (
        <>
          <img className="block h-9 w-auto dark:hidden" src="/brand/logo-wordmark-light.svg" alt={text} />
          <img className="hidden h-9 w-auto dark:block" src="/brand/logo-wordmark-dark.svg" alt={text} />
        </>
      ) : <LogoMark className={className} />}
    </span>
  );
}

export function AppLogo({
  href,
  label,
  className,
  textClassName,
  text,
  showText = true,
}: {
  href?: string | null;
  className?: string;
  textClassName?: string;
  label?: string;
  text?: string;
  showText?: boolean;
}) {
  if (href === null) {
    return (
      <LogoImage
        className={className}
        textClassName={textClassName}
        text={text}
        showText={showText}
      />
    );
  }

  // WCAG 2.5.3 (Label in Name): a hardcoded "Home Page" label overrides the
  // visible wordmark, so the accessible name no longer contains the text a
  // speech-input user can see and say. Let the wordmark name the link, and
  // only supply a label when the logo renders icon-only (no visible text).
  const accessibleLabel = label ?? (showText ? undefined : 'Home Page');

  return (
    <Link
      aria-label={accessibleLabel}
      className="inline-flex"
      href={href ?? '/'}
      prefetch={true}
    >
      <LogoImage
        className={className}
        textClassName={textClassName}
        text={text}
        showText={showText}
      />
    </Link>
  );
}
