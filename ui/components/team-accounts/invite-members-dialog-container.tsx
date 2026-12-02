'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useState,
  useTransition,
} from 'react';

import {
  zodResolver,
} from '@hookform/resolvers/zod';
import {
  Mail,
  Plus,
  X,
} from 'lucide-react';
import {
  type UseFieldArrayReturn,
  type UseFormReturn,
  useFieldArray,
  useForm,
} from 'react-hook-form';
import {
  useTranslation,
} from 'react-i18next';
import {
  toast,
} from 'sonner';

import {
  FormMessage,
} from '~/components/app/form-message';
import {
  Trans,
} from '~/components/app/trans';
import {
  Alert,
  AlertDescription,
} from '~/components/ui/alert';
import {
  Button,
} from '~/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '~/components/ui/dialog';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
} from '~/components/ui/form';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '~/components/ui/input-group';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '~/components/ui/tooltip';
import {
  createInvitation,
} from '~/lib/accounts/accounts-client';
import {
  invitableRoles,
  invitationLink,
} from '~/lib/accounts/accounts-wire';
import {
  InviteMembersSchema,
} from '~/lib/accounts/invite-members.schema';

import {
  InvitationLink,
} from './invitation-link';
import {
  MembershipRoleSelector,
} from './membership-role-selector';

// At most this many rows per submit, so the burst of requests stays small.
const MAX_ROWS = 5;

type Row = { email: string; role: string };
type FormValues = { invitations: Row[] };
type IssuedLink = { email: string; link: string };

// The invite dialog: up to five rows of address and role. The roles offered are the person's own and
// the less privileged ones (the Control API refuses a higher one). Each row is one
// CreateAccountInvitation. The Control API sends no mail, so the answer is the links to hand out; a
// row the API refuses is reported by its address.
export function InviteMembersDialogContainer({
  accountId,
  ownRole,
  onInvited,
  children,
}: React.PropsWithChildren<{
  accountId: string;
  ownRole: string;
  onInvited: () => void;
}>) {
  const roles = invitableRoles(ownRole);
  const [issued, setIssued] = useState<IssuedLink[] | null>(null);
  const [open, setOpen] = useState(false);
  const { t } = useTranslation('teams');
  const [refused, setRefused] = useState<string[]>([]);
  const [pending, startTransition] = useTransition();

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (next) return;
    setIssued(null);
    setRefused([]);
  };

  const sendAll = (values: FormValues) =>
    startTransition(async () => {
      const toastId = toast.loading(t('invitingMembers'));
      const links: IssuedLink[] = [];
      const rejected: string[] = [];

      for (const { email, role } of values.invitations) {
        try {
          const result = await createInvitation(accountId, email, role);
          if (result.token) {
            links.push({
              email: result.email || email,
              link: invitationLink(window.location.origin, result.token),
            });
          }
        } catch {
          rejected.push(email);
        }
      }

      setRefused(rejected);
      if (links.length === 0) {
        toast.error(t('inviteMembersErrorMessage'), { id: toastId });
        return;
      }
      toast.success(t('inviteMembersSuccessMessage'), { id: toastId });
      onInvited();
      setIssued(links);
    });

  return (
    <Dialog modal open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>{children}</DialogTrigger>

      <DialogContent onInteractOutside={(event) => event.preventDefault()}>
        <DialogHeader>
          <DialogTitle>
            <Trans i18nKey={issued ? 'teams:invitationLinksHeading' : 'teams:inviteMembersHeading'} />
          </DialogTitle>
          <DialogDescription>
            <Trans i18nKey={issued ? 'teams:invitationLinkHint' : 'teams:inviteMembersDescription'} />
          </DialogDescription>
        </DialogHeader>

        {issued ? (
          <div data-test="invitation-links" className="flex flex-col space-y-4">
            {issued.map(({ email, link }) => (
              <InvitationLink key={email} email={email} link={link} />
            ))}
            {refused.length > 0 && <RefusedNotice emails={refused} />}
            <Button type="button" onClick={() => setOpen(false)}>
              <Trans i18nKey="common:close" defaults={'Close'} />
            </Button>
          </div>
        ) : (
          <>
            <InviteMembersForm roles={roles} pending={pending} onSubmit={sendAll} />
            {refused.length > 0 && <RefusedNotice emails={refused} testId={'invite-failed'} />}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

function RefusedNotice({ emails, testId }: { emails: string[]; testId?: string }) {
  return (
    <Alert variant="destructive" data-test={testId}>
      <AlertDescription>
        <Trans i18nKey="teams:inviteSomeFailed" values={{ emails: emails.join(', ') }} />
      </AlertDescription>
    </Alert>
  );
}

// A new row offers the developer role when the person may invite it, else the first role they may.
function blankRow(roles: string[]): Row {
  const preferred = 'developer';
  return { email: '', role: roles.includes(preferred) ? preferred : (roles[0] ?? preferred) };
}

function InviteMembersForm({
  roles,
  pending,
  onSubmit,
}: {
  roles: string[];
  pending: boolean;
  onSubmit: (values: FormValues) => void;
}) {
  const form = useForm<FormValues>({
    defaultValues: { invitations: [blankRow(roles)] },
    resolver: zodResolver(InviteMembersSchema),
    reValidateMode: 'onSubmit',
    shouldUseNativeValidation: true,
  });
  const rows = useFieldArray({ control: form.control, name: 'invitations' });

  return (
    <Form {...form}>
      <form
        data-test="invite-members-form"
        className="flex flex-col space-y-8"
        onSubmit={form.handleSubmit(onSubmit)}
      >
        <div className="flex flex-col gap-y-2.5">
          {rows.fields.map((row, index) => (
            <InviteRow key={row.id} index={index} roles={roles} form={form} rows={rows} />
          ))}

          {rows.fields.length < MAX_ROWS && (
            <div>
              <Button
                type="button"
                variant="link"
                size="sm"
                disabled={pending}
                data-test="add-new-invite-button"
                onClick={() => rows.append(blankRow(roles))}
              >
                <Plus className="mr-1 h-3" />
                <span>
                  <Trans i18nKey="teams:addAnotherMemberButtonLabel" />
                </span>
              </Button>
            </div>
          )}
        </div>

        <Button type="submit" disabled={pending}>
          <Trans i18nKey={pending ? 'teams:invitingMembers' : 'teams:inviteMembersButtonLabel'} />
        </Button>
      </form>
    </Form>
  );
}

function InviteRow({
  index,
  roles,
  form,
  rows,
}: {
  index: number;
  roles: string[];
  form: UseFormReturn<FormValues>;
  rows: UseFieldArrayReturn<FormValues, 'invitations'>;
}) {
  const { t } = useTranslation('teams');
  const emailName = `invitations.${index}.email` as const;
  const roleName = `invitations.${index}.role` as const;
  const removeLabel = t('removeInviteButtonLabel');

  return (
    <div data-test="invite-member-form-item">
      <div className="flex items-end gap-x-2">
        <InputGroup className="w-full bg-background">
          <InputGroupAddon align="inline-start">
            <Mail className="h-4 w-4" />
          </InputGroupAddon>
          <FormField
            name={emailName}
            render={({ field }) => (
              <FormItem className="w-full">
                <FormControl>
                  <InputGroupInput
                    required
                    type="email"
                    data-test="invite-email-input"
                    placeholder={t('emailPlaceholder')}
                    {...field}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </InputGroup>

        <FormField
          name={roleName}
          render={({ field }) => (
            <FormItem>
              <FormControl>
                <MembershipRoleSelector
                  roles={roles}
                  value={field.value}
                  triggerClassName={'bg-muted m-0'}
                  onChange={(role) => form.setValue(field.name, role)}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <div className="flex items-end justify-end">
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  aria-label={removeLabel}
                  data-test="remove-invite-button"
                  disabled={rows.fields.length <= 1}
                  onClick={() => {
                    rows.remove(index);
                    form.clearErrors(emailName);
                  }}
                >
                  <X className="h-4" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>{removeLabel}</TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </div>
    </div>
  );
}
