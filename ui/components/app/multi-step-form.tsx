// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { Children, createContext, isValidElement, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';

import { Check } from 'lucide-react';
import type { FieldErrors, FieldValues, Path, UseFormReturn } from 'react-hook-form';
import { z } from 'zod';

import { cn } from '~/lib/utils';

// A form that is filled in over several steps, on react-hook-form and zod. The form has one schema whose keys are the
// steps (`createStepSchema`), so the fields of a step are `<step>.<field>` and a step can be checked on its own.
// `MultiStepForm` shows one `MultiStepFormStep` at a time, in the order they are written; "Next" checks the fields of
// the step that is shown and moves on only when they are valid; the form is submitted on the last step.

/** One schema for the whole form: a key for each step, with the fields of that step. */
export function createStepSchema<Steps extends z.ZodRawShape>(steps: Steps) {
  return z.object(steps);
}

type StepSchema = z.ZodType<FieldValues, FieldValues>;

/** Where the form stands among its steps. */
export interface StepPosition {
  /** The name of the step that is shown. */
  currentStep: string;
  currentStepIndex: number;
  totalSteps: number;
  isFirstStep: boolean;
  isLastStep: boolean;
}

/** The position for an index; an index outside the steps is taken as the nearest step. */
export function stepPosition(steps: readonly string[], index: number): StepPosition {
  const last = Math.max(steps.length - 1, 0);
  const currentStepIndex = Math.min(Math.max(index, 0), last);
  return {
    currentStep: steps[currentStepIndex] ?? '',
    currentStepIndex,
    totalSteps: steps.length,
    isFirstStep: currentStepIndex === 0,
    isLastStep: currentStepIndex === last,
  };
}

/** The index of the first step, in the order of the steps, that has an error; nothing when none has. */
export function firstInvalidStep(steps: readonly string[], errors: Record<string, unknown>): number | undefined {
  const index = steps.findIndex((step) => errors[step] !== undefined);
  return index === -1 ? undefined : index;
}

/**
 * Whether a click on a button of the form is to be ignored. A "Next" button that becomes the submit button of the last
 * step is the same element with another `type`, so the second click of a double-click on the next-to-last step lands on
 * a submit button. A repeated click (`clickCount` above one) never submits.
 */
export function ignoresRepeatedSubmitClick({ clickCount, isSubmitButton }: { clickCount: number; isSubmitButton: boolean }): boolean {
  return isSubmitButton && clickCount > 1;
}

/** What `firstFocusable` needs of an element: the DOM elements fit. */
export interface FocusCandidate {
  disabled?: boolean;
  type?: string;
  tagName?: string;
  isContentEditable?: boolean;
  tabIndex: number;
  closest(selector: string): unknown;
}

/** The parts of the form that are not a step: their fields are not what a new step puts the cursor in. */
const CHROME_SELECTOR = '[data-slot="multi-step-form-header"], [data-slot="multi-step-form-footer"]';

/**
 * The first element, in the order given, that a person can type into or pick from and that belongs to a step. A button is
 * only the answer when the step has no field: a toolbar before an editor must not take the cursor from the editor.
 */
export function firstFocusable<T extends FocusCandidate>(candidates: Iterable<T>): T | undefined {
  let firstButton: T | undefined;
  for (const candidate of candidates) {
    // A code editor marks its editable area tabindex -1 and handles focus itself; it is still the field of the step.
    const reachable = candidate.tabIndex >= 0 || candidate.isContentEditable === true;
    if (candidate.disabled || candidate.type === 'hidden' || !reachable) continue;
    if (candidate.closest(CHROME_SELECTOR)) continue;
    if (candidate.tagName?.toUpperCase() === 'BUTTON') {
      firstButton ??= candidate;
      continue;
    }
    return candidate;
  }
  return firstButton;
}

const FIELD_SELECTOR = 'input, select, textarea, [contenteditable="true"], [role="combobox"], button';

/**
 * The step a form is on, apart from React so that it can be driven and tested without a browser. `validate` checks the
 * fields of one step and says whether they are valid.
 */
export function createStepController(options: { validate: (step: string) => boolean | Promise<boolean> }) {
  let index = 0;
  const listeners = new Set<() => void>();

  const moveTo = (next: number) => {
    if (next === index) return;
    index = next;
    listeners.forEach((listener) => listener());
  };

  const next = async (steps: readonly string[]): Promise<boolean> => {
    const from = stepPosition(steps, index);
    if (from.isLastStep) return false;
    const valid = await options.validate(from.currentStep);
    // A second press while the check ran has already moved the form: this one must not move it again.
    if (!valid || stepPosition(steps, index).currentStepIndex !== from.currentStepIndex) return false;
    moveTo(from.currentStepIndex + 1);
    return true;
  };

  return {
    getIndex: () => index,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** Checks the step that is shown and moves to the next one when it is valid. Says whether it moved. */
    next,
    /** Goes back one step. Nothing is checked: what was typed stays in the form. */
    prev() {
      moveTo(Math.max(index - 1, 0));
    },
    goTo(steps: readonly string[], target: number) {
      moveTo(stepPosition(steps, target).currentStepIndex);
    },
    /**
     * What a submit of the form does: before the last step it moves on (the Enter key in a field submits a form), on
     * the last step it runs `send`.
     */
    async submit(steps: readonly string[], send: () => void | Promise<void>) {
      if (stepPosition(steps, index).isLastStep) {
        await send();
      } else {
        await next(steps);
      }
    },
  };
}

/** What the parts of a multi-step form are told. */
export interface MultiStepFormContextValue<Values extends FieldValues = FieldValues> extends StepPosition {
  form: UseFormReturn<Values>;
  /** Checks the fields of the step that is shown and moves on when they are valid. */
  nextStep: () => void;
  prevStep: () => void;
  goToStep: (index: number) => void;
  /** The submit of the form: pending from the moment the values are handed over until `onSubmit` has ended. */
  mutation: { isPending: boolean };
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any -- the values are typed where the context is read.
const MultiStepFormContext = createContext<MultiStepFormContextValue<any> | null>(null);

/** The form and the position among the steps, for a part inside `MultiStepForm`. */
export function useMultiStepFormContext<Schema extends StepSchema = StepSchema>() {
  const context = useContext(MultiStepFormContext);
  if (!context) throw new Error('useMultiStepFormContext must be used inside a MultiStepForm');
  return context as MultiStepFormContextValue<z.output<Schema>>;
}

/** Gives its child, a function, what `useMultiStepFormContext` returns: for a header or footer written in place. */
export function MultiStepFormContextProvider({ children }: { children: (context: MultiStepFormContextValue) => React.ReactNode }) {
  return children(useMultiStepFormContext());
}

/** A step: its content is shown while the form is on it. `name` is the key of the step in the schema. */
export function MultiStepFormStep({ name, children }: { name: string; children: React.ReactNode }) {
  const { currentStep } = useMultiStepFormContext();
  return currentStep === name ? <>{children}</> : null;
}

/** What stands above the steps, for example the stepper. */
export function MultiStepFormHeader({ className, ...props }: React.ComponentProps<'div'>) {
  return <div data-slot="multi-step-form-header" className={cn(className)} {...props} />;
}

/** What stands below the steps: the buttons. */
export function MultiStepFormFooter({ className, ...props }: React.ComponentProps<'div'>) {
  return <div data-slot="multi-step-form-footer" className={cn(className)} {...props} />;
}

export interface MultiStepFormProps<Schema extends StepSchema> {
  /** The schema of `createStepSchema`. It is the one the resolver of `form` checks; here it types the values. */
  schema: Schema;
  form: UseFormReturn<z.output<Schema>>;
  onSubmit: (values: z.output<Schema>) => void | Promise<void>;
  className?: string;
  children: React.ReactNode;
}

export function MultiStepForm<Schema extends StepSchema>({ form, onSubmit, className, children }: MultiStepFormProps<Schema>) {
  // The steps are the `MultiStepFormStep` children, in the order written.
  const steps = Children.toArray(children).flatMap((child) =>
    isValidElement<{ name: string }>(child) && child.type === MultiStepFormStep ? [child.props.name] : [],
  );
  const stepsKey = steps.join('\n');

  const [controller] = useState(() =>
    createStepController({ validate: (step) => form.trigger(step as Path<z.output<Schema>>, { shouldFocus: true }) }),
  );
  const index = useSyncExternalStore(controller.subscribe, controller.getIndex, controller.getIndex);
  const [isPending, setIsPending] = useState(false);

  // When the step changes, the cursor goes to the first field of the new step (not on the first render).
  const formRef = useRef<HTMLFormElement>(null);
  const shownIndex = useRef(index);
  useEffect(() => {
    if (shownIndex.current === index) return;
    shownIndex.current = index;
    const form = formRef.current;
    if (!form) return;
    // A field that already has the cursor (the wrong field react-hook-form focused) keeps it.
    const keepsTheCursor = () => {
      const active = document.activeElement;
      return Boolean(active && active !== document.body && active.tagName !== 'BUTTON' && form.contains(active));
    };
    if (keepsTheCursor()) return;
    const find = () => firstFocusable(form.querySelectorAll<HTMLElement & { disabled?: boolean; type?: string }>(FIELD_SELECTOR));
    const isField = (element: HTMLElement | undefined) => element !== undefined && element.tagName !== 'BUTTON';
    const first = find();
    if (first && isField(first)) {
      first.focus();
      return;
    }
    const fallbackButton = first;
    // A step whose field is still loading (an editor loaded on demand) shows only its buttons at first: wait a moment for the
    // field, and take a button only when none comes.
    const observer = new MutationObserver(() => {
      const found = find();
      if (found && isField(found) && !keepsTheCursor()) {
        stop();
        found.focus();
      }
    });
    const timer = window.setTimeout(() => {
      stop();
      if (!keepsTheCursor()) fallbackButton?.focus();
    }, 1500);
    function stop() {
      observer.disconnect();
      window.clearTimeout(timer);
    }
    observer.observe(form, { childList: true, subtree: true });
    return stop;
  }, [index]);

  const context = useMemo<MultiStepFormContextValue<z.output<Schema>>>(() => {
    const names = stepsKey.split('\n');
    return {
      ...stepPosition(names, index),
      form,
      // In a task of its own, after the click has ended. A "Next" button that becomes the submit button of the last
      // step is the same element with another `type`; moved within the click, the browser would submit the form with it.
      nextStep: () => void setTimeout(() => void controller.next(names), 0),
      prevStep: () => controller.prev(),
      goToStep: (target) => controller.goTo(names, target),
      mutation: { isPending },
    };
  }, [controller, form, index, isPending, stepsKey]);

  const send = form.handleSubmit(
    async (values) => {
      setIsPending(true);
      try {
        await onSubmit(values);
      } finally {
        setIsPending(false);
      }
    },
    // The whole form is checked on submit. A wrong field of an earlier step would not be seen: go to its step.
    (errors: FieldErrors) => {
      const invalid = firstInvalidStep(steps, errors);
      if (invalid !== undefined) controller.goTo(steps, invalid);
    },
  );

  return (
    <MultiStepFormContext.Provider value={context}>
      <form
        ref={formRef}
        noValidate
        className={cn('flex flex-col', className)}
        onClickCapture={(event) => {
          const button = event.target instanceof Element ? event.target.closest('button') : null;
          if (button && ignoresRepeatedSubmitClick({ clickCount: event.detail, isSubmitButton: button.type === 'submit' })) {
            event.preventDefault();
          }
        }}
        onSubmit={(event) => {
          event.preventDefault();
          void controller.submit(steps, () => send(event));
        }}
      >
        {children}
      </form>
    </MultiStepFormContext.Provider>
  );
}

/** The steps of a wizard in a row: the ones done carry a tick, the one shown is marked, the rest are still to come. */
export function WizardStepper({ steps, currentStep, className }: { steps: readonly string[]; currentStep: number; className?: string }) {
  return (
    <ol data-slot="wizard-stepper" className={cn('flex flex-wrap items-center gap-x-4 gap-y-2', className)}>
      {steps.map((label, index) => {
        const state = index < currentStep ? 'complete' : index === currentStep ? 'current' : 'upcoming';
        return (
          <li
            key={label}
            data-state={state}
            aria-current={state === 'current' ? 'step' : undefined}
            className={cn('flex items-center gap-2 text-sm', state === 'current' ? 'text-foreground font-medium' : 'text-muted-foreground')}
          >
            <span
              className={cn(
                'flex size-7 shrink-0 items-center justify-center rounded-full border text-xs font-medium',
                state === 'complete' && 'border-primary bg-primary text-primary-foreground',
                state === 'current' && 'border-primary text-primary',
              )}
            >
              {state === 'complete' ? <Check className="size-4" aria-hidden /> : index + 1}
            </span>
            <span>{label}</span>
          </li>
        );
      })}
    </ol>
  );
}

/**
 * A group of fields of a wizard step under a title. `actions` stands beside the title (a count, a button);
 * `className` goes to the fields and may replace their spacing.
 */
export function WizardSection({
  title,
  description,
  actions,
  className,
  children,
}: {
  title: React.ReactNode;
  description?: React.ReactNode;
  actions?: React.ReactNode;
  className?: string;
  children?: React.ReactNode;
}) {
  return (
    <section data-slot="wizard-section" className="flex flex-col gap-6">
      <header className="flex items-start justify-between gap-4">
        <div className="flex flex-col gap-1">
          <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
          {description ? <p className="text-muted-foreground text-sm">{description}</p> : null}
        </div>
        {actions ? <div className="shrink-0">{actions}</div> : null}
      </header>
      <div className={cn('space-y-6', className)}>{children}</div>
    </section>
  );
}
