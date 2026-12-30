// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useRouter } from "next/navigation";
import { useState, useTransition } from "react";

import { toast } from "sonner";

import { Button } from "~/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "~/components/ui/dialog";
import { Input } from "~/components/ui/input";
import { Label } from "~/components/ui/label";

import { createPlanAction, updatePlanAction } from "../actions";
import { type PlanForm, type PlanRow, validatePlanForm } from "../_lib/plan-wire";

const empty: PlanForm = { key: "", name: "", description: "", currency: "", baseFee: "", includedCredits: "0", creditPrice: "" };

const formOf = (p: PlanRow): PlanForm => ({
  key: p.key,
  name: p.name,
  description: p.description,
  currency: p.currency,
  baseFee: p.baseFee,
  includedCredits: String(p.includedCredits),
  creditPrice: p.creditPrice,
});

interface Props {
  /** A draft to edit; without it the dialog creates version 1 of a new plan. */
  draft?: PlanRow;
}

/** Creates a plan or edits its draft. The key and the currency are chosen once and then fixed. */
export function PlanFormDialog({ draft, children }: React.PropsWithChildren<Props>) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<PlanForm>(draft ? formOf(draft) : empty);
  const [pending, start] = useTransition();
  const errors = validatePlanForm(form);
  const set = (field: keyof PlanForm) => (e: React.ChangeEvent<HTMLInputElement>) => setForm({ ...form, [field]: field === "currency" ? e.target.value.toUpperCase() : e.target.value });

  const save = () =>
    start(async () => {
      const result = draft ? await updatePlanAction(form, draft.version) : await createPlanAction(form);
      if (!result.success) {
        toast.error(result.error);
        return;
      }
      toast.success(draft ? "The draft was saved." : "The plan was created as a draft.");
      setOpen(false);
      if (!draft) setForm(empty);
      router.refresh();
    });

  const field = (name: keyof PlanForm, label: string, opts: { disabled?: boolean; hint?: string; inputMode?: "numeric" | "decimal" } = {}) => (
    <div className="flex flex-col gap-y-1">
      <Label htmlFor={`plan-${name}`}>{label}</Label>
      <Input
        id={`plan-${name}`}
        value={form[name]}
        onChange={set(name)}
        disabled={opts.disabled}
        inputMode={opts.inputMode}
        aria-invalid={form[name] !== "" && errors[name] !== undefined}
        data-test={`plan-${name}`}
      />
      {form[name] !== "" && errors[name] ? <p className="text-destructive text-xs">{errors[name]}</p> : opts.hint ? <p className="text-muted-foreground text-xs">{opts.hint}</p> : null}
    </div>
  );

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>{children}</DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{draft ? `Edit ${draft.key} version ${draft.version}` : "New plan"}</DialogTitle>
          <DialogDescription>
            {draft ? "Only a draft can be edited. The key and the currency cannot change." : "A new plan starts as a draft and is not offered to accounts until it is published."}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          {field("key", "Key", { disabled: !!draft, hint: "Lower case letters, digits, - and _." })}
          {field("name", "Name")}
          {field("description", "Description")}
          {field("currency", "Currency", { disabled: !!draft, hint: "ISO 4217 code, for example EUR. There is no default." })}
          {field("baseFee", "Fee per month", { inputMode: "decimal", hint: "Leave empty for a plan with no fee." })}
          {field("includedCredits", "Included credits per month", { inputMode: "numeric" })}
          {field("creditPrice", "Price per credit beyond them", { inputMode: "decimal", hint: "Leave empty when usage beyond them is not priced." })}
        </div>
        <DialogFooter>
          <Button variant="secondary" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button disabled={Object.keys(errors).length > 0 || pending} onClick={save} data-test="plan-save">
            {draft ? "Save draft" : "Create plan"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
