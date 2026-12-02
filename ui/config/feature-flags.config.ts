// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { z } from 'zod';

type LanguagePriority = 'user' | 'application';

// A flag read from NEXT_PUBLIC_<name>: when the value is missing the message names the variable.
const requiredFlag = (envName: string, description: string) =>
  z
    .boolean({
      error: (issue) => (issue.input === undefined ? `Provide the variable ${envName}` : undefined),
    })
    .describe(description);

const optionalFlag = (description: string) => z.boolean().describe(description);

const FeatureFlagsSchema = z.object({
  enableThemeToggle: requiredFlag('NEXT_PUBLIC_ENABLE_THEME_TOGGLE', 'Enable theme toggle in the user interface.'),
  enableAccountDeletion: requiredFlag(
    'NEXT_PUBLIC_ENABLE_PERSONAL_ACCOUNT_DELETION',
    'Enable personal account deletion.',
  ),
  enableTeamDeletion: requiredFlag('NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS_DELETION', 'Enable team deletion.'),
  enableTeamAccounts: requiredFlag('NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS', 'Enable team accounts.'),
  enableTeamCreation: requiredFlag('NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS_CREATION', 'Enable team creation.'),
  enablePersonalAccountBilling: requiredFlag(
    'NEXT_PUBLIC_ENABLE_PERSONAL_ACCOUNT_BILLING',
    'Enable personal account billing.',
  ),
  enableTeamAccountBilling: requiredFlag(
    'NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS_BILLING',
    'Enable team account billing.',
  ),
  languagePriority: z
    .enum(['user', 'application'], {
      error: (issue) =>
        issue.input === undefined ? 'Provide the variable NEXT_PUBLIC_LANGUAGE_PRIORITY' : undefined,
    })
    .default('application')
    .describe(
      "If set to user, use the user's preferred language. If set to application, use the application's default language.",
    ),
  enableNotifications: requiredFlag('NEXT_PUBLIC_ENABLE_NOTIFICATIONS', 'Enable notifications functionality'),
  realtimeNotifications: requiredFlag(
    'NEXT_PUBLIC_REALTIME_NOTIFICATIONS',
    'Enable realtime for the notifications functionality',
  ),
  enableVersionUpdater: requiredFlag('NEXT_PUBLIC_ENABLE_VERSION_UPDATER', 'Enable version updater'),
  enableLiveKitVoice: optionalFlag('Enable LiveKit voice agent chat.'),
  enableElevenLabsConvai: optionalFlag('Enable ElevenLabs ConvAI embedded voice widget.'),
  enableExtensionMarketplace: optionalFlag('Enable the curated extension marketplace for workspaces.'),
  enableWorkflowAuthoring: optionalFlag(
    'Enable workflow authoring (the Automation section / Workflow definitions) in the workspace sidebar. Off by default until the workflow builder is beta-ready.',
  ),
  enableFeedbackWidget: optionalFlag(
    'Enable the in-app feedback widget that files bugs/feature requests as issues.',
  ),
  enableGettingStartedLeaderboard: optionalFlag(
    "Enable the anonymized getting-started onboarding leaderboard (shows only the current user's own rank + workspace aggregates, never other members' identities). Off by default pending data-protection sign-off.",
  ),
});

// Only the string "true" turns a flag on; any other string turns it off; no value takes the fallback.
function readFlag(raw: unknown, fallback: boolean) {
  return typeof raw === 'string' ? raw === 'true' : fallback;
}

// process.env.NEXT_PUBLIC_* is written out in full: Next.js substitutes it at build time by that exact text.

const featureFlags = FeatureFlagsSchema.parse({
  enableThemeToggle: readFlag(process.env.NEXT_PUBLIC_ENABLE_THEME_TOGGLE, true),
  enableAccountDeletion: readFlag(process.env.NEXT_PUBLIC_ENABLE_PERSONAL_ACCOUNT_DELETION, false),
  enableTeamDeletion: readFlag(process.env.NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS_DELETION, false),
  enableTeamAccounts: readFlag(process.env.NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS, true),
  enableTeamCreation: readFlag(process.env.NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS_CREATION, true),
  enablePersonalAccountBilling: readFlag(process.env.NEXT_PUBLIC_ENABLE_PERSONAL_ACCOUNT_BILLING, false),
  enableTeamAccountBilling: readFlag(process.env.NEXT_PUBLIC_ENABLE_TEAM_ACCOUNTS_BILLING, false),
  languagePriority: process.env.NEXT_PUBLIC_LANGUAGE_PRIORITY as LanguagePriority,
  enableNotifications: readFlag(process.env.NEXT_PUBLIC_ENABLE_NOTIFICATIONS, true),
  realtimeNotifications: readFlag(process.env.NEXT_PUBLIC_REALTIME_NOTIFICATIONS, false),
  enableVersionUpdater: readFlag(process.env.NEXT_PUBLIC_ENABLE_VERSION_UPDATER, false),
  enableLiveKitVoice: readFlag(process.env.NEXT_PUBLIC_ENABLE_LIVEKIT_VOICE, false),
  enableElevenLabsConvai: readFlag(process.env.NEXT_PUBLIC_ENABLE_ELEVENLABS_CONVAI, false),
  enableExtensionMarketplace: readFlag(process.env.NEXT_PUBLIC_ENABLE_EXTENSION_MARKETPLACE, false),
  enableWorkflowAuthoring: readFlag(process.env.NEXT_PUBLIC_ENABLE_WORKFLOW_AUTHORING, false),
  enableFeedbackWidget: readFlag(process.env.NEXT_PUBLIC_ENABLE_FEEDBACK_WIDGET, false),
  enableGettingStartedLeaderboard: readFlag(process.env.NEXT_PUBLIC_ENABLE_GETTING_STARTED_LEADERBOARD, false),
} satisfies z.infer<typeof FeatureFlagsSchema>);

export default featureFlags;
