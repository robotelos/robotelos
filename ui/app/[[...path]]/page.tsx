"use client";

import dynamic from "next/dynamic";
import { usePathname } from "next/navigation";

import { StartRedirect } from "../start-redirect";

const PublicRoutes = dynamic(() => import("./_components/public-routes"), { ssr: false });

export default function Page() {
  // Only the start page leads into the workspace frame; /join and the older workspace routes stay as they are.
  const pathname = usePathname();
  if (pathname === "/") return <StartRedirect fallback={<PublicRoutes />} />;
  return <PublicRoutes />;
}
