import { describe, expect, it } from 'vitest';

import {
  type AiProvider,
  VISION_INPUT_ACCEPT_ATTRIBUTE,
  formatTokenCount,
  isSupportedVisionInputMimeType,
  modelCapabilityLabel,
  parseModelCapabilities,
  supportsImageGeneration,
  supportsVisionInput,
} from './model.js';

describe('ollama provider', () => {
  it('is an AiProvider; infers no vision, but explicit metadata wins', () => {
    const provider: AiProvider = 'ollama';
    expect(supportsVisionInput({ provider, modelId: 'llama3' })).toBe(false);
    expect(
      supportsVisionInput({ provider, modelId: 'llava', metadata: { supportsVisionInput: true } }),
    ).toBe(true);
  });
});

describe('vision input capability', () => {
  it('treats explicit metadata as authoritative in both directions', () => {
    // The escape hatch that makes Azure workable: a deployment named
    // "prod-vision-1" tells us nothing, so the tenant states the answer.
    expect(
      supportsVisionInput({
        provider: 'azure',
        modelId: 'prod-vision-1',
        metadata: { supportsVisionInput: true },
      }),
    ).toBe(true);

    // And it can veto a positive inference — e.g. a gateway that proxies the
    // name but strips image support.
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        metadata: { supportsVisionInput: false },
      }),
    ).toBe(false);
  });

  it('infers support for known vision families', () => {
    expect(supportsVisionInput({ provider: 'openai', modelId: 'gpt-4o' })).toBe(
      true,
    );
    // Dated snapshots and suffixed deployment names must still resolve.
    expect(
      supportsVisionInput({ provider: 'openai', modelId: 'gpt-4o-2024-11-20' }),
    ).toBe(true);
    expect(
      supportsVisionInput({
        provider: 'anthropic',
        modelId: 'claude-sonnet-5',
      }),
    ).toBe(true);
    expect(
      supportsVisionInput({ provider: 'google', modelId: 'gemini-2.0-flash' }),
    ).toBe(true);
  });

  it('defaults to false for anything it cannot vouch for', () => {
    // Fail closed: attaching an image to a model that rejects it is a
    // mid-conversation provider 400, worse than silently staying text-only.
    expect(
      supportsVisionInput({ provider: 'azure', modelId: 'prod-deployment-7' }),
    ).toBe(false);
    expect(
      supportsVisionInput({ provider: 'cohere', modelId: 'command-r-plus' }),
    ).toBe(false);
    expect(
      supportsVisionInput({ provider: 'made-up', modelId: 'gpt-4o' }),
    ).toBe(false);
  });

  it('refuses non-vision variants that share a vision family name', () => {
    // `gpt-4o-transcribe` matches the gpt-4o fragment but takes audio, and an
    // image *generation* model takes a prompt rather than an image.
    expect(
      supportsVisionInput({ provider: 'openai', modelId: 'gpt-4o-transcribe' }),
    ).toBe(false);
    expect(
      supportsVisionInput({ provider: 'openai', modelId: 'gpt-image-1' }),
    ).toBe(false);
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'text-embedding-3-large',
      }),
    ).toBe(false);
  });

  it('never reports vision for an embedding model', () => {
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        modelType: 'embedding',
      }),
    ).toBe(false);
  });
});

describe('declared capabilities drive vision support', () => {
  it('honours a declared vision capability', () => {
    expect(
      supportsVisionInput({
        provider: 'azure',
        modelId: 'opaque-deployment',
        capabilities: ['vision', 'function_calling'],
      }),
    ).toBe(true);
  });

  it('treats a declared list without vision as a real no', () => {
    // The important case: the id says gpt-4o, but someone recorded that this
    // deployment is text-only. Inference must not override that.
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        capabilities: ['function_calling', 'streaming'],
      }),
    ).toBe(false);
  });

  it('falls back to inference when nothing was declared', () => {
    // Rows predating the column must keep working.
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        capabilities: [],
      }),
    ).toBe(true);
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        capabilities: null,
      }),
    ).toBe(true);
  });

  it('fails closed when a declaration parses to nothing recognised', () => {
    // A typo, or a vocabulary we are behind on, is still a statement about the
    // model. Falling through to inference here would answer `true` for a
    // gpt-4o deployment the tenant just described as something else.
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        capabilities: ['multimodal'],
      }),
    ).toBe(false);
  });

  it('is false for an image-type model, however it is declared', () => {
    // An image generator is not a conversation, so there is no attach control
    // to offer. Guarded as "anything not chat" so a type added later fails
    // closed rather than inheriting the affordance.
    expect(
      supportsVisionInput({
        provider: 'azure',
        modelId: 'gpt-image-1',
        modelType: 'image',
        capabilities: ['vision'],
      }),
    ).toBe(false);
  });

  it('still lets the metadata override veto a declared capability', () => {
    expect(
      supportsVisionInput({
        provider: 'openai',
        modelId: 'gpt-4o',
        capabilities: ['vision'],
        metadata: { supportsVisionInput: false },
      }),
    ).toBe(false);
  });
});

describe('capability list normalisation', () => {
  it('normalises case, spacing and duplicates while preserving order', () => {
    expect(
      parseModelCapabilities([
        'Vision',
        'function calling',
        'tool-choice',
        'vision',
      ]),
    ).toEqual(['vision', 'function_calling', 'tool_choice']);
  });

  it('drops entries outside the vocabulary and non-strings', () => {
    // A typo'd flag rendered as a chip would claim a capability nothing honours.
    expect(
      parseModelCapabilities(['vision', 'telepathy', 42, null, '']),
    ).toEqual(['vision']);
    expect(parseModelCapabilities('vision')).toEqual([]);
    expect(parseModelCapabilities(undefined)).toEqual([]);
  });
});

describe('card formatting', () => {
  it('renders token counts compactly', () => {
    expect(formatTokenCount(200000)).toBe('200k');
    expect(formatTokenCount(128000)).toBe('128k');
    expect(formatTokenCount(1048576)).toBe('1049k');
    expect(formatTokenCount(512)).toBe('512');
  });

  it('renders a dash for absent or nonsensical values', () => {
    expect(formatTokenCount(null)).toBe('–');
    expect(formatTokenCount(undefined)).toBe('–');
    expect(formatTokenCount(0)).toBe('–');
    expect(formatTokenCount(-5)).toBe('–');
  });

  it('labels capabilities for display', () => {
    expect(modelCapabilityLabel('vision')).toBe('Vision');
    expect(modelCapabilityLabel('function_calling')).toBe('Function calling');
    expect(modelCapabilityLabel('pdf')).toBe('PDF');
    // Kept literal so it matches provider documentation.
    expect(modelCapabilityLabel('assistant_prefill')).toBe('assistant_prefill');
  });
});

describe('vision input mime types', () => {
  it('accepts the formats every vision provider supports', () => {
    expect(isSupportedVisionInputMimeType('image/png')).toBe(true);
    expect(isSupportedVisionInputMimeType('image/jpeg')).toBe(true);
    // Browsers append parameters; the check must tolerate them.
    expect(isSupportedVisionInputMimeType('image/png; charset=binary')).toBe(
      true,
    );
  });

  it('rejects SVG and non-image types', () => {
    // SVG can carry script and no provider accepts it as image input.
    expect(isSupportedVisionInputMimeType('image/svg+xml')).toBe(false);
    expect(isSupportedVisionInputMimeType('application/pdf')).toBe(false);
    expect(isSupportedVisionInputMimeType('text/plain')).toBe(false);
  });

  it('exposes an accept attribute that excludes SVG', () => {
    expect(VISION_INPUT_ACCEPT_ATTRIBUTE).toContain('image/png');
    expect(VISION_INPUT_ACCEPT_ATTRIBUTE).not.toContain('svg');
  });
});

describe('image generation capability', () => {
  it('is true when the tenant declared it', () => {
    expect(
      supportsImageGeneration({
        provider: 'azure',
        modelId: 'gpt-image-1',
        capabilities: ['image_generation'],
      }),
    ).toBe(true);
  });

  it('does not follow from vision', () => {
    // Image in and image out are separate capabilities. A vision model that
    // cannot draw must not be offered a drawing tool — the agent would promise
    // a picture and then fail mid-conversation.
    expect(
      supportsImageGeneration({
        provider: 'openai',
        modelId: 'gpt-4o',
        capabilities: ['vision'],
      }),
    ).toBe(false);
  });

  it('never infers from the model id, however obvious the name', () => {
    // Deliberately unlike supportsVisionInput. Guessing wrong costs a rejected
    // attachment there; here it costs a broken promise, so the catalogue has to
    // say so explicitly.
    expect(
      supportsImageGeneration({
        provider: 'openai',
        modelId: 'gpt-image-1',
        capabilities: null,
      }),
    ).toBe(false);
    expect(
      supportsImageGeneration({
        provider: 'openai',
        modelId: 'dall-e-3',
      }),
    ).toBe(false);
  });

  it('fails closed when a declaration parses to nothing recognised', () => {
    expect(
      supportsImageGeneration({
        provider: 'azure',
        modelId: 'gpt-image-1',
        capabilities: ['draws_pictures'],
      }),
    ).toBe(false);
  });

  it('lets an explicit metadata override win in both directions', () => {
    expect(
      supportsImageGeneration({
        provider: 'azure',
        modelId: 'gpt-image-1',
        capabilities: ['image_generation'],
        metadata: { supportsImageGeneration: false },
      }),
    ).toBe(false);
    expect(
      supportsImageGeneration({
        provider: 'azure',
        modelId: 'anything',
        metadata: { supportsImageGeneration: true },
      }),
    ).toBe(true);
  });

  it('is false for an embedding model', () => {
    expect(
      supportsImageGeneration({
        provider: 'openai',
        modelId: 'gpt-image-1',
        modelType: 'embedding',
        capabilities: ['image_generation'],
      }),
    ).toBe(false);
  });

  it('is implied by the image model type, with nothing declared', () => {
    // An `image` row is an image generator by definition — that is what the
    // type means. Requiring the capability too would let a correctly
    // catalogued image model read as incapable of its only job.
    expect(
      supportsImageGeneration({
        provider: 'azure',
        modelId: 'gpt-image-1',
        modelType: 'image',
      }),
    ).toBe(true);
  });

  it('still lets the override veto an image-type row', () => {
    expect(
      supportsImageGeneration({
        provider: 'azure',
        modelId: 'gpt-image-1',
        modelType: 'image',
        metadata: { supportsImageGeneration: false },
      }),
    ).toBe(false);
  });

  it('is a recognised flag with a readable label', () => {
    expect(parseModelCapabilities(['image_generation'])).toEqual([
      'image_generation',
    ]);
    expect(modelCapabilityLabel('image_generation')).toBe('Image generation');
  });
});
