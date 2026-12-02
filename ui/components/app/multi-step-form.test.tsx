// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { zodResolver } from '@hookform/resolvers/zod';
import { useForm } from 'react-hook-form';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { z } from 'zod';

import {
  MultiStepForm,
  MultiStepFormContextProvider,
  MultiStepFormFooter,
  MultiStepFormHeader,
  MultiStepFormStep,
  WizardSection,
  WizardStepper,
  createStepController,
  createStepSchema,
  firstFocusable,
  firstInvalidStep,
  ignoresRepeatedSubmitClick,
  stepPosition,
  useMultiStepFormContext,
} from './multi-step-form';

const steps = ['basics', 'content', 'review'];

describe('createStepSchema', () => {
  const schema = createStepSchema({
    basics: z.object({ name: z.string().min(1, 'Name is required') }),
    content: z.object({ text: z.string() }),
  });

  it('makes one schema whose keys are the steps, each with the fields of its step', () => {
    expect(schema.safeParse({ basics: { name: 'a' }, content: { text: '' } }).success).toBe(true);
    expect(Object.keys(schema.shape)).toEqual(['basics', 'content']);
  });

  it('reports a wrong field under the step it belongs to', () => {
    const result = schema.safeParse({ basics: { name: '' }, content: { text: '' } });
    expect(result.success).toBe(false);
    expect(result.error?.issues.map((issue) => issue.path.join('.'))).toEqual(['basics.name']);
  });
});

describe('stepPosition', () => {
  it('says which step is shown and whether it is the first or the last', () => {
    expect(stepPosition(steps, 0)).toEqual({ currentStep: 'basics', currentStepIndex: 0, totalSteps: 3, isFirstStep: true, isLastStep: false });
    expect(stepPosition(steps, 1)).toMatchObject({ currentStep: 'content', isFirstStep: false, isLastStep: false });
    expect(stepPosition(steps, 2)).toMatchObject({ currentStep: 'review', isFirstStep: false, isLastStep: true });
  });

  it('is first and last at once when there is one step', () => {
    expect(stepPosition(['only'], 0)).toMatchObject({ isFirstStep: true, isLastStep: true });
  });

  it('stays inside the steps when the index is outside them', () => {
    expect(stepPosition(steps, 7)).toMatchObject({ currentStep: 'review', currentStepIndex: 2 });
    expect(stepPosition(steps, -1)).toMatchObject({ currentStep: 'basics', currentStepIndex: 0 });
  });
});

describe('firstInvalidStep', () => {
  it('is the first step, in the order of the steps, that has an error', () => {
    expect(firstInvalidStep(steps, { review: {}, content: {} })).toBe(1);
    expect(firstInvalidStep(steps, { basics: { name: { message: 'x' } } })).toBe(0);
  });

  it('is nothing when no step has an error', () => {
    expect(firstInvalidStep(steps, {})).toBeUndefined();
    expect(firstInvalidStep(steps, { root: {} })).toBeUndefined();
  });
});

describe('ignoresRepeatedSubmitClick', () => {
  it('ignores the second click of a double-click on a submit button, which may have been the Next button a moment ago', () => {
    expect(ignoresRepeatedSubmitClick({ clickCount: 2, isSubmitButton: true })).toBe(true);
    expect(ignoresRepeatedSubmitClick({ clickCount: 3, isSubmitButton: true })).toBe(true);
  });

  it('lets a single click submit, and never touches a click that is not on a submit button', () => {
    expect(ignoresRepeatedSubmitClick({ clickCount: 1, isSubmitButton: true })).toBe(false);
    expect(ignoresRepeatedSubmitClick({ clickCount: 0, isSubmitButton: true })).toBe(false);
    expect(ignoresRepeatedSubmitClick({ clickCount: 2, isSubmitButton: false })).toBe(false);
  });
});

describe('firstFocusable', () => {
  const field = (over: Record<string, unknown> = {}) => ({ disabled: false, type: 'text', tabIndex: 0, inChrome: false, ...over });
  const asCandidate = (f: ReturnType<typeof field>) => ({ ...f, closest: () => (f.inChrome ? {} : null) });

  it('is the first field in document order', () => {
    const a = asCandidate(field({ id: 'a' }));
    const b = asCandidate(field({ id: 'b' }));
    expect(firstFocusable([a, b])).toBe(a);
  });

  it('skips disabled, hidden and unreachable fields and the header and footer of the form', () => {
    const wanted = asCandidate(field({ id: 'wanted' }));
    const skipped = [
      asCandidate(field({ disabled: true })),
      asCandidate(field({ type: 'hidden' })),
      asCandidate(field({ tabIndex: -1 })),
      asCandidate(field({ inChrome: true })),
    ];
    expect(firstFocusable([...skipped, wanted])).toBe(wanted);
  });

  it('prefers a field to a button, even when a button (an editor toolbar, say) comes first', () => {
    const toolbarButton = asCandidate(field({ id: 'edit-tab', tagName: 'BUTTON', type: 'button' }));
    const input = asCandidate(field({ id: 'text', tagName: 'TEXTAREA', type: 'textarea' }));
    expect(firstFocusable([toolbarButton, input])).toBe(input);
  });

  it('falls back to the first button when a step has no field', () => {
    const first = asCandidate(field({ id: 'one', tagName: 'BUTTON', type: 'button' }));
    const second = asCandidate(field({ id: 'two', tagName: 'BUTTON', type: 'button' }));
    expect(firstFocusable([first, second])).toBe(first);
  });

  it('takes an editable area that has tabindex -1 (a code editor keeps its focus handling to itself), but not a plain element with tabindex -1', () => {
    const editor = asCandidate(field({ id: 'editor', tagName: 'DIV', type: undefined, tabIndex: -1, isContentEditable: true }));
    const plain = asCandidate(field({ id: 'plain', tagName: 'INPUT', tabIndex: -1 }));
    expect(firstFocusable([plain, editor])).toBe(editor);
  });

  it('is nothing when the step has no field', () => {
    expect(firstFocusable([])).toBeUndefined();
    expect(firstFocusable([asCandidate(field({ disabled: true }))])).toBeUndefined();
  });
});

describe('createStepController', () => {
  const valid = () => true;

  it('starts at the first step', () => {
    expect(createStepController({ validate: valid }).getIndex()).toBe(0);
  });

  it('checks the fields of the step that is shown, and of no other step, before it moves on', async () => {
    const validate = vi.fn(() => true);
    const controller = createStepController({ validate });

    expect(await controller.next(steps)).toBe(true);
    expect(validate).toHaveBeenCalledExactlyOnceWith('basics');
    expect(controller.getIndex()).toBe(1);

    await controller.next(steps);
    expect(validate).toHaveBeenLastCalledWith('content');
    expect(controller.getIndex()).toBe(2);
  });

  it('stays on the step while its fields are not valid', async () => {
    let ok = false;
    const controller = createStepController({ validate: () => ok });

    expect(await controller.next(steps)).toBe(false);
    expect(controller.getIndex()).toBe(0);

    ok = true;
    expect(await controller.next(steps)).toBe(true);
    expect(controller.getIndex()).toBe(1);
  });

  it('waits for a check that takes time', async () => {
    let finish: (valid: boolean) => void = () => {};
    const controller = createStepController({ validate: () => new Promise<boolean>((resolve) => (finish = resolve)) });

    const moving = controller.next(steps);
    expect(controller.getIndex()).toBe(0);
    finish(true);
    await moving;
    expect(controller.getIndex()).toBe(1);
  });

  it('moves one step when Next is pressed twice while the check runs', async () => {
    const pending: Array<(valid: boolean) => void> = [];
    const controller = createStepController({ validate: () => new Promise<boolean>((resolve) => pending.push(resolve)) });

    const first = controller.next(steps);
    const second = controller.next(steps);
    pending.forEach((resolve) => resolve(true));
    await Promise.all([first, second]);
    expect(controller.getIndex()).toBe(1);
  });

  it('does not move past the last step', async () => {
    const controller = createStepController({ validate: valid });
    await controller.next(steps);
    await controller.next(steps);
    expect(await controller.next(steps)).toBe(false);
    expect(controller.getIndex()).toBe(2);
  });

  it('goes back without checking anything, and not before the first step', async () => {
    const validate = vi.fn(() => true);
    const controller = createStepController({ validate });
    await controller.next(steps);
    validate.mockClear();

    controller.prev();
    expect(controller.getIndex()).toBe(0);
    controller.prev();
    expect(controller.getIndex()).toBe(0);
    expect(validate).not.toHaveBeenCalled();
  });

  it('jumps to a step, and stays inside the steps', () => {
    const controller = createStepController({ validate: valid });
    controller.goTo(steps, 2);
    expect(controller.getIndex()).toBe(2);
    controller.goTo(steps, 9);
    expect(controller.getIndex()).toBe(2);
    controller.goTo(steps, -4);
    expect(controller.getIndex()).toBe(0);
  });

  it('tells its listeners when the step changes, and only then', async () => {
    let ok = false;
    const controller = createStepController({ validate: () => ok });
    const listener = vi.fn();
    const stop = controller.subscribe(listener);

    await controller.next(steps);
    controller.prev();
    expect(listener).not.toHaveBeenCalled();

    ok = true;
    await controller.next(steps);
    expect(listener).toHaveBeenCalledOnce();

    stop();
    controller.prev();
    expect(listener).toHaveBeenCalledOnce();
  });

  describe('submit', () => {
    it('moves on instead of submitting while the last step is not reached, as the Enter key in a field asks for', async () => {
      const send = vi.fn();
      const controller = createStepController({ validate: valid });

      await controller.submit(steps, send);
      expect(send).not.toHaveBeenCalled();
      expect(controller.getIndex()).toBe(1);
    });

    it('does not move on from a step that is not valid', async () => {
      const send = vi.fn();
      const controller = createStepController({ validate: () => false });

      await controller.submit(steps, send);
      expect(send).not.toHaveBeenCalled();
      expect(controller.getIndex()).toBe(0);
    });

    it('submits on the last step', async () => {
      const send = vi.fn();
      const controller = createStepController({ validate: valid });
      controller.goTo(steps, 2);

      await controller.submit(steps, send);
      expect(send).toHaveBeenCalledOnce();
      expect(controller.getIndex()).toBe(2);
    });
  });
});

describe('MultiStepForm', () => {
  const schema = createStepSchema({
    basics: z.object({ name: z.string().min(1) }),
    content: z.object({ text: z.string() }),
  });

  function StepBody({ label }: { label: string }) {
    const { form, currentStep } = useMultiStepFormContext<typeof schema>();
    return (
      <p data-test="step-body">
        {label} of {currentStep}, name is {form.getValues('basics.name')}
      </p>
    );
  }

  function Wizard() {
    const form = useForm<z.infer<typeof schema>>({
      resolver: zodResolver(schema),
      defaultValues: { basics: { name: 'ada' }, content: { text: '' } },
    });
    return (
      <MultiStepForm schema={schema} form={form} onSubmit={() => {}} className="max-w-4xl gap-8">
        <MultiStepFormHeader className="border-b pb-6">
          <MultiStepFormContextProvider>
            {({ currentStepIndex, totalSteps }) => (
              <span data-test="progress">
                {currentStepIndex + 1}/{totalSteps}
              </span>
            )}
          </MultiStepFormContextProvider>
        </MultiStepFormHeader>
        <MultiStepFormStep name="basics">
          <StepBody label="first" />
        </MultiStepFormStep>
        <MultiStepFormStep name="content">
          <StepBody label="second" />
        </MultiStepFormStep>
        <MultiStepFormFooter className="border-t pt-6">
          <MultiStepFormContextProvider>
            {({ isFirstStep, isLastStep, mutation, nextStep, prevStep }) => (
              <span data-test="footer">
                first:{String(isFirstStep)} last:{String(isLastStep)} pending:{String(mutation.isPending)} {typeof nextStep} {typeof prevStep}
              </span>
            )}
          </MultiStepFormContextProvider>
        </MultiStepFormFooter>
      </MultiStepForm>
    );
  }

  it('is a form with the classes of the caller that the browser does not check itself', () => {
    const html = renderToStaticMarkup(<Wizard />);
    expect(html).toMatch(/^<form[^>]*class="[^"]*max-w-4xl gap-8/);
    expect(html).toMatch(/^<form[^>]*noValidate/i);
  });

  it('shows the first step only, between its header and its footer', () => {
    const html = renderToStaticMarkup(<Wizard />);
    expect(html).toContain('first of basics, name is ada');
    expect(html).not.toContain('second of');
    expect(html.indexOf('data-test="progress"')).toBeLessThan(html.indexOf('data-test="step-body"'));
    expect(html.indexOf('data-test="step-body"')).toBeLessThan(html.indexOf('data-test="footer"'));
    expect(html).toMatch(/<div[^>]*class="[^"]*border-b pb-6[^"]*"[^>]*><span data-test="progress">/);
    expect(html).toMatch(/<div[^>]*class="[^"]*border-t pt-6[^"]*"[^>]*><span data-test="footer">/);
  });

  it('counts the steps it was given and tells its parts where the form stands', () => {
    const html = renderToStaticMarkup(<Wizard />);
    expect(html).toContain('<span data-test="progress">1/2</span>');
    expect(html).toContain('first:true last:false pending:false function function');
  });

  it('refuses a part that is used outside of a form', () => {
    expect(() => renderToStaticMarkup(<StepBody label="lost" />)).toThrow(/MultiStepForm/);
  });
});

describe('WizardStepper', () => {
  const item = (html: string, label: string) => new RegExp(`<li[^>]*>(?:(?!</li>).)*${label}(?:(?!</li>).)*</li>`).exec(html)?.[0] ?? '';

  it('lists the steps in order, numbered from one', () => {
    const html = renderToStaticMarkup(<WizardStepper steps={['Basics', 'Content', 'Review']} currentStep={0} />);
    expect(html).toMatch(/^<ol/);
    expect(html.match(/<li/g)).toHaveLength(3);
    expect(html.indexOf('Basics')).toBeLessThan(html.indexOf('Content'));
    expect(item(html, 'Content')).toContain('>2<');
    expect(item(html, 'Review')).toContain('>3<');
  });

  it('marks the step that is shown, the steps that are done and the steps to come', () => {
    const html = renderToStaticMarkup(<WizardStepper steps={['Basics', 'Content', 'Review']} currentStep={1} />);
    expect(item(html, 'Basics')).toContain('data-state="complete"');
    expect(item(html, 'Content')).toContain('data-state="current"');
    expect(item(html, 'Content')).toContain('aria-current="step"');
    expect(item(html, 'Review')).toContain('data-state="upcoming"');
    expect(item(html, 'Basics')).not.toContain('aria-current');
    expect(item(html, 'Review')).not.toContain('aria-current');
  });

  it('shows a tick in place of the number of a step that is done', () => {
    const html = renderToStaticMarkup(<WizardStepper steps={['Basics', 'Content']} currentStep={1} />);
    expect(item(html, 'Basics')).toContain('<svg');
    expect(item(html, 'Basics')).not.toContain('>1<');
    expect(item(html, 'Content')).not.toContain('<svg');
  });
});

describe('WizardSection', () => {
  it('heads its fields with a title and a description', () => {
    const html = renderToStaticMarkup(
      <WizardSection title="Skill basics" description="Identify the skill.">
        <input name="name" />
      </WizardSection>,
    );
    expect(html).toMatch(/^<section/);
    expect(html).toMatch(/<h2[^>]*>Skill basics<\/h2>/);
    expect(html).toMatch(/<p[^>]*>Identify the skill\.<\/p>/);
    expect(html.indexOf('Identify the skill.')).toBeLessThan(html.indexOf('<input'));
  });

  it('shows what the caller puts beside the title, for example a count', () => {
    const html = renderToStaticMarkup(
      <WizardSection title="Examples" actions={<span data-test="count">3/5</span>} className="space-y-4">
        <input name="example" />
      </WizardSection>,
    );
    const header = html.slice(html.indexOf('<header'), html.indexOf('</header>'));
    expect(header).toContain('Examples');
    expect(header).toContain('<span data-test="count">3/5</span>');
    // The spacing of the caller replaces the spacing of the section.
    expect(html).toMatch(/<div[^>]*class="space-y-4"[^>]*><input/);
  });

  it('leaves the description out when there is none, and puts the classes of the caller on the fields', () => {
    const html = renderToStaticMarkup(
      <WizardSection title="Review" className="text-sm">
        <b>content</b>
      </WizardSection>,
    );
    expect(html).not.toContain('<p');
    expect(html).toMatch(/<div[^>]*class="[^"]*text-sm[^"]*"[^>]*><b>content<\/b><\/div>/);
  });
});
