import { isSupportedDocumentInputMimeType } from './document-input';
import { isSupportedVisionInputMimeType } from './model';

// ─────────────────────────────────────────────────────────────────────────────
// attachment-decision — one rule for "may this file be attached", covering both
// kind and size.
//
// R10 Phase 0. Size was previously not checked ANYWHERE: a picked file was read
// straight into a base64 data URL and persisted in the message, so a 200MB upload
// had nothing stopping it. Kind and size live together because the caps differ by
// kind and a caller that had to remember to apply both separately would forget
// one — as the code did.
//
// Pure, and in the domain, so the picker and the upload route enforce the same
// rule. The client check is a courtesy that fails fast; the route is the
// authority, because a client can be bypassed.
// ─────────────────────────────────────────────────────────────────────────────

/**
 * Per-image ceiling: 5MB.
 *
 * Set by the TIGHTEST provider limit rather than by our own storage — an image is
 * forwarded to the model, and a provider that rejects it fails the turn
 * mid-conversation. Being told at pick time is strictly better than a 400 after
 * the user has waited.
 */
export const MAX_IMAGE_ATTACHMENT_BYTES = 5 * 1024 * 1024;

/**
 * Per-document ceiling: 25MB.
 *
 * Larger than an image because a document is not forwarded to any provider — it
 * only has to reach storage and then the workspace. Matches `publish_file`'s read
 * cap, so a file this platform will deliver is a file it will also accept. Still
 * well under the bucket's own 50MB `file_size_limit`, so the refusal happens here
 * with a readable message rather than at upload with an opaque one.
 */
export const MAX_DOCUMENT_ATTACHMENT_BYTES = 25 * 1024 * 1024;

/**
 * Everything one turn may carry: 32MB.
 *
 * The per-file caps do not bound a request, because a user can pick many files.
 * This is what stops thirty documents in one message.
 */
export const MAX_ATTACHMENT_TOTAL_BYTES = 32 * 1024 * 1024;

export type AttachmentKind = 'image' | 'document';

/** Which rule refused a file, so a host can show its own translated message. */
export type AttachmentRefusalCode =
  | 'unsupportedType'
  | 'imagesNotSupported'
  | 'documentsNotSupported'
  | 'empty'
  | 'imageTooLarge'
  | 'documentTooLarge'
  | 'totalTooLarge';

export type AttachmentDecision =
  | { accepted: true; kind: AttachmentKind }
  /**
   * Refused, with a reason written for the user rather than for a log (English),
   * and the rule as `code` with the values it names in `params` (already
   * formatted, e.g. `limit: '5 MB'`), for a host with its own copy.
   */
  | {
      accepted: false;
      reason: string;
      code: AttachmentRefusalCode;
      params: Record<string, string>;
    };

function megabytes(bytes: number): string {
  const mb = bytes / (1024 * 1024);
  // One decimal only when it is not a whole number: "5 MB" reads better than
  // "5.0 MB", and "1.5 MB" is more useful than "2 MB".
  return `${Number.isInteger(mb) ? mb : mb.toFixed(1)} MB`;
}

function label(fileName: string | undefined, suffix: string): string {
  return fileName ? `${fileName}: ${suffix}` : suffix;
}

/**
 * Whether a picked file may be attached, and as what.
 *
 * Image and document are gated on different things: an image goes into the
 * model's context and needs a vision-capable model; a document goes into the
 * agent's workspace and needs a workspace. See `document-input.ts`.
 */
export function decideAttachment(input: {
  mimeType: string;
  sizeBytes: number;
  fileName?: string;
  /** The chat model declares vision input. */
  allowImages: boolean;
  /** The agent has a workspace to receive the file. */
  allowDocuments: boolean;
  /** Bytes already queued for this turn, for the per-turn budget. */
  alreadyQueuedBytes?: number;
}): AttachmentDecision {
  const { fileName } = input;
  const isImage = isSupportedVisionInputMimeType(input.mimeType);
  const isDocument = isSupportedDocumentInputMimeType(input.mimeType);

  // Kind first: a refusal the user can act on ("this agent cannot read
  // documents") beats one about size for a file that was never eligible.
  if (!isImage && !isDocument) {
    return {
      accepted: false,
      reason: label(
        fileName,
        `this file type is not supported (${input.mimeType || 'unknown type'}).`,
      ),
      code: 'unsupportedType',
      params: { mimeType: input.mimeType || 'unknown type' },
    };
  }
  if (isImage && !input.allowImages) {
    return {
      accepted: false,
      reason: label(
        fileName,
        'this agent’s model cannot read an image. Choose an agent on a ' +
          'vision-capable model.',
      ),
      code: 'imagesNotSupported',
      params: {},
    };
  }
  if (isDocument && !input.allowDocuments) {
    return {
      accepted: false,
      reason: label(
        fileName,
        'this agent has no workspace to read a document in. Enable a ' +
          'workspace on the agent, or attach an image instead.',
      ),
      code: 'documentsNotSupported',
      params: {},
    };
  }

  const kind: AttachmentKind = isImage ? 'image' : 'document';

  if (input.sizeBytes <= 0) {
    return {
      accepted: false,
      reason: label(fileName, 'the file is empty.'),
      code: 'empty',
      params: {},
    };
  }

  const perFileLimit =
    kind === 'image'
      ? MAX_IMAGE_ATTACHMENT_BYTES
      : MAX_DOCUMENT_ATTACHMENT_BYTES;
  if (input.sizeBytes > perFileLimit) {
    return {
      accepted: false,
      reason: label(
        fileName,
        `${megabytes(input.sizeBytes)} is over the ${megabytes(
          perFileLimit,
        )} limit for ${kind === 'image' ? 'an image' : 'a document'}.`,
      ),
      code: kind === 'image' ? 'imageTooLarge' : 'documentTooLarge',
      params: {
        size: megabytes(input.sizeBytes),
        limit: megabytes(perFileLimit),
      },
    };
  }

  const queued = input.alreadyQueuedBytes ?? 0;
  if (queued + input.sizeBytes > MAX_ATTACHMENT_TOTAL_BYTES) {
    return {
      accepted: false,
      reason: label(
        fileName,
        `this would exceed the ${megabytes(
          MAX_ATTACHMENT_TOTAL_BYTES,
        )} total for one message. Send fewer files.`,
      ),
      code: 'totalTooLarge',
      params: { limit: megabytes(MAX_ATTACHMENT_TOTAL_BYTES) },
    };
  }

  return { accepted: true, kind };
}
