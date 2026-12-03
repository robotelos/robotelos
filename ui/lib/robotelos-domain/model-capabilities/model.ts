// ─────────────────────────────────────────────────────────────────────────────
// Model capabilities — what a configured model can accept, beyond text.
//
// `ai_models` records provider, model id and `model_type` ('chat' | 'embedding'),
// but nothing about modality support. Rather than add an enum value or a column,
// this reads an explicit flag out of the existing `metadata` jsonb and falls back
// to inference from the model id.
//
// The default is deliberately **false**: sending an image to a model that cannot
// accept one is a provider-side 400 mid-conversation, which is a worse failure
// than declining to attach it. Explicit configuration always wins over
// inference — which matters most on Azure, where the "model id" is a deployment
// name the tenant chose and may say nothing about the underlying model.
// ─────────────────────────────────────────────────────────────────────────────

/** Providers the catalog can hold; mirrors the create-ai-model tool's enum. */
export type AiProvider =
  | 'openai'
  | 'azure'
  | 'anthropic'
  | 'google'
  | 'aws'
  | 'huggingface'
  | 'cohere'
  | 'ollama';

/** The `metadata` key a tenant sets to override inference. */
export const VISION_INPUT_METADATA_KEY = 'supportsVisionInput';
/** `ai_models.metadata` override for image *output*, mirroring the vision key. */
export const IMAGE_GENERATION_METADATA_KEY = 'supportsImageGeneration';

export interface ModelCapabilityInput {
  readonly provider: string;
  readonly modelId: string;
  /** `ai_models.metadata`; an explicit boolean here is authoritative. */
  readonly metadata?: Readonly<Record<string, unknown>> | null;
  /**
   * `ai_models.model_type` — which slot the row belongs to, i.e. the interface
   * it speaks. Only a `chat` row can accept image *input*, and only a chat row
   * is offered an attach control at all.
   */
  readonly modelType?: 'chat' | 'embedding' | 'image';
  /**
   * `ai_model_versions.capabilities` — what the tenant declared about this
   * model. Preferred over id inference whenever it has been filled in.
   */
  readonly capabilities?: readonly string[] | null;
}

/**
 * Model-id fragments that indicate vision support, per provider.
 *
 * Matched case-insensitively as substrings so dated snapshots and suffixed
 * deployment names (`gpt-4o-2024-11-20`, `claude-sonnet-5-eu`) still resolve.
 */
const VISION_MODEL_FRAGMENTS: Readonly<Record<string, readonly string[]>> = {
  openai: [
    'gpt-4o',
    'gpt-4.1',
    'gpt-4-turbo',
    'gpt-4-vision',
    'gpt-5',
    'o3',
    'o4',
  ],
  // Azure serves the same families; ids are deployment names, so a tenant that
  // named its deployment something opaque must set the metadata flag instead.
  azure: [
    'gpt-4o',
    'gpt-4.1',
    'gpt-4-turbo',
    'gpt-4-vision',
    'gpt-5',
    'o3',
    'o4',
  ],
  // Every Claude model from 3 onward accepts images; none emit them.
  anthropic: [
    'claude-3',
    'claude-sonnet',
    'claude-opus',
    'claude-haiku',
    'claude-fable',
  ],
  google: ['gemini'],
  aws: ['claude-3', 'claude-sonnet', 'claude-opus', 'claude-haiku', 'nova'],
};

/**
 * Fragments that override a positive family match. `gpt-4o` matches the vision
 * list, but a transcription or TTS variant of it does not accept image input.
 */
const NON_VISION_FRAGMENTS: readonly string[] = [
  'embedding',
  'transcribe',
  'whisper',
  'tts',
  'moderation',
  'image', // a dedicated image *generation* model takes a prompt, not an image
];

/**
 * Whether this model accepts image input (vision).
 *
 * Explicit `metadata.supportsVisionInput` wins; otherwise inferred from the
 * model id. Unknown models return `false` — callers should degrade to text
 * rather than risk a mid-conversation provider rejection.
 */
export function supportsVisionInput(input: ModelCapabilityInput): boolean {
  // Only a chat row can take image input in the sense this gate means — an
  // attach control on a conversation. Written as "anything not chat" rather
  // than listing types, so a type added later fails closed instead of
  // inheriting an affordance nobody considered.
  if (input.modelType !== undefined && input.modelType !== 'chat') {
    return false;
  }

  const explicit = input.metadata?.[VISION_INPUT_METADATA_KEY];
  if (typeof explicit === 'boolean') {
    return explicit;
  }

  // Declared capabilities beat inference. A declaration means someone recorded
  // what this model does, so absence of `vision` is a real "no" rather than
  // "unknown" — otherwise a model declared as text-only would still get images
  // attached on the strength of its name.
  //
  // Keyed on whether anything was *declared*, not on whether it parsed: a list
  // of flags we do not recognise (a typo, or a vocabulary we are behind on) is
  // still a statement about the model, and must not silently fall through to
  // inference that can answer the opposite.
  if (Array.isArray(input.capabilities) && input.capabilities.length > 0) {
    return parseModelCapabilities(input.capabilities).includes('vision');
  }

  const modelId = input.modelId.toLowerCase();

  if (NON_VISION_FRAGMENTS.some((fragment) => modelId.includes(fragment))) {
    return false;
  }

  const fragments = VISION_MODEL_FRAGMENTS[input.provider.toLowerCase()];
  if (!fragments) {
    return false;
  }

  return fragments.some((fragment) => modelId.includes(fragment));
}

/**
 * Whether this model can *produce* an image.
 *
 * The mirror of {@link supportsVisionInput}, with one deliberate difference: no
 * model-id inference. Vision inference exists because tenants had unlabelled
 * chat models already in the catalogue and guessing wrong only costs a rejected
 * attachment. Guessing wrong here would offer a drawing tool to a model that
 * cannot draw, and the failure surfaces mid-conversation after the agent has
 * already promised a picture. Declared or explicit, or `false`.
 *
 * A model that generates images is not required to accept them, so this is
 * never derived from `vision`.
 */
export function supportsImageGeneration(input: ModelCapabilityInput): boolean {
  if (input.modelType === 'embedding') {
    return false;
  }

  // The override still wins, including against the type below, so a
  // misconfigured row can be corrected without editing the catalogue's shape.
  const explicit = input.metadata?.[IMAGE_GENERATION_METADATA_KEY];
  if (typeof explicit === 'boolean') {
    return explicit;
  }

  // An `image` row *is* an image generator — that is what the type means.
  // Requiring the capability as well would let a correctly catalogued image
  // model read as incapable of the only thing it does.
  if (input.modelType === 'image') {
    return true;
  }

  // Same "declared beats parsed" rule as vision: a list we cannot fully read is
  // still a statement about the model, so it is answered from the declaration
  // rather than falling through to a default.
  if (Array.isArray(input.capabilities) && input.capabilities.length > 0) {
    return parseModelCapabilities(input.capabilities).includes(
      'image_generation',
    );
  }

  return false;
}

/** Mime types accepted as image input; the intersection every vision provider supports. */
const VISION_INPUT_MIME_TYPES: ReadonlySet<string> = new Set([
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/gif',
]);

/**
 * Whether a mime type may be attached as image input.
 *
 * Deliberately narrower than the browser's `accept="image/*"`: SVG is excluded
 * (script carrier, and no provider accepts it), as are exotic formats providers
 * reject with an opaque error.
 */
export function isSupportedVisionInputMimeType(mimeType: string): boolean {
  return VISION_INPUT_MIME_TYPES.has(
    mimeType.toLowerCase().split(';')[0]!.trim(),
  );
}

/** `accept` attribute for a file picker offering image input. */
export const VISION_INPUT_ACCEPT_ATTRIBUTE = [...VISION_INPUT_MIME_TYPES].join(
  ',',
);

// ─────────────────────────────────────────────────────────────────────────────
// Declared model metadata — what a tenant records about a configured model.
//
// Stored on `ai_model_versions` alongside `provider` / `model_id`, because these
// are facts about *that* provider model. A version row already pins the pair, so
// re-pointing a model at a different provider model correctly leaves the old
// row's declared facts behind instead of silently inheriting them.
//
// Pricing is deliberately absent — it already lives in `model_pricing_catalog`
// (platform-global, admin-managed). Duplicating it per account would create two
// sources of truth for billing.
// ─────────────────────────────────────────────────────────────────────────────

/**
 * Capability vocabulary. A flat list rather than a DB enum: capability sets grow
 * as providers ship features, and a new flag should not require a migration.
 */
export const MODEL_CAPABILITIES = [
  'vision',
  // Image *output*. Distinct from `vision`, which is image input — a model can
  // have either, both, or neither, and conflating them is how you offer an
  // attach button on a model that only draws.
  //
  // Two provider shapes both land under this flag, because from the platform's
  // side the question is only "can this model produce an image":
  //   - a dedicated image model (gpt-image-1) called via the images API
  //   - a chat model emitting image parts natively (Gemini's TEXT+IMAGE
  //     response modalities)
  // Which shape applies is a property of the provider adapter, not of the
  // catalogue, so it is deliberately not encoded here.
  'image_generation',
  'function_calling',
  'streaming',
  'reasoning',
  'caching',
  'structured_output',
  'schema',
  'tool_choice',
  'computer_use',
  'assistant_prefill',
  'pdf',
] as const;

export type ModelCapability = (typeof MODEL_CAPABILITIES)[number];

const CAPABILITY_SET: ReadonlySet<string> = new Set(MODEL_CAPABILITIES);

/** Human label for a capability chip. */
export function modelCapabilityLabel(capability: string): string {
  // Shown verbatim in provider docs, so keep it literal rather than
  // prettifying it into something a user cannot search for.
  if (capability === 'assistant_prefill') {
    return 'assistant_prefill';
  }
  if (capability === 'pdf') {
    return 'PDF';
  }
  const spaced = capability.replace(/_/g, ' ');
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

/**
 * Normalise a stored capability list.
 *
 * Unknown entries are dropped rather than rendered: a typo'd flag would appear
 * as a chip no code path honours, which reads as a supported capability that
 * silently does nothing. Order is preserved and duplicates collapse.
 */
export function parseModelCapabilities(value: unknown): ModelCapability[] {
  if (!Array.isArray(value)) {
    return [];
  }

  const seen = new Set<string>();
  const result: ModelCapability[] = [];

  for (const entry of value) {
    if (typeof entry !== 'string') {
      continue;
    }
    const normalized = entry
      .trim()
      .toLowerCase()
      .replace(/[\s-]+/g, '_');
    if (!CAPABILITY_SET.has(normalized) || seen.has(normalized)) {
      continue;
    }
    seen.add(normalized);
    result.push(normalized as ModelCapability);
  }

  return result;
}

/**
 * Compact token count for a model card — `200000` → `200k`.
 *
 * Decimal (÷1000) rather than binary: the figure is a human-facing
 * approximation, and a tenant who typed `128000` should read back `128k`.
 */
export function formatTokenCount(tokens: number | null | undefined): string {
  if (typeof tokens !== 'number' || !Number.isFinite(tokens) || tokens <= 0) {
    return '–';
  }
  if (tokens < 1000) {
    return String(Math.round(tokens));
  }
  return `${Math.round(tokens / 1000)}k`;
}
