import { VISION_INPUT_ACCEPT_ATTRIBUTE } from './model';

// ─────────────────────────────────────────────────────────────────────────────
// document-input — what may be attached as a FILE rather than as an image.
//
// The two paths are gated on different things, and keeping them apart is the
// point of this module:
//
//   image     → the model's context   → needs a vision-capable model
//   document  → the agent's workspace → needs a workspace
//
// A document is never sent to the model as bytes. It is written into the
// workspace for a script to read, which is why the model's capabilities are
// irrelevant here and why this works on the DT gateway at all: `/v1/responses`
// and `/v1/files` both 403 there, so provider-side document input is unavailable
// no matter what a model declares.
//
// It also keeps the trust story straight. An uploaded document is
// attacker-controlled input; routing it to a script in a sandbox is the boundary
// R6 Track C describes, whereas pushing it into the prompt puts unvalidated
// bytes in front of the model with no boundary at all.
// ─────────────────────────────────────────────────────────────────────────────

/**
 * Mime types accepted as document input.
 *
 * Deliberately not "any file". Every entry here lands in a directory a sandbox
 * executes in, so the list is what a skill can actually read — not what a user
 * might plausibly drag onto the page.
 *
 * Absent on purpose:
 *   * `text/html` and `image/svg+xml` — script carriers. The generated-media
 *     bucket refuses them on the way out for the same reason.
 *   * archives (`application/zip`) — a zip bomb is a parser problem we have no
 *     bound for yet, and unpacking is a decision, not a default.
 *   * `application/octet-stream` — the browser's shrug. Accepting it would make
 *     this list meaningless, since any refused type can be sent under it.
 *   * `.pptx` / `.xlsx` — nothing can read them yet. Same rule as the outbound
 *     allow-list: a type joins when something can handle it.
 */
const DOCUMENT_INPUT_MIME_TYPES: ReadonlySet<string> = new Set([
  'application/pdf',
  'text/plain',
  'text/markdown',
  'text/csv',
  'application/json',
  // Readable by a skill script (a zip of XML), and the one Office format this
  // platform can also produce.
  'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
]);

/** Whether a mime type may be attached as a document. */
export function isSupportedDocumentInputMimeType(mimeType: string): boolean {
  if (!mimeType) {
    return false;
  }
  return DOCUMENT_INPUT_MIME_TYPES.has(
    mimeType.toLowerCase().split(';')[0]!.trim(),
  );
}

/** `accept` attribute for a file picker offering document input. */
export const DOCUMENT_INPUT_ACCEPT_ATTRIBUTE = [
  ...DOCUMENT_INPUT_MIME_TYPES,
].join(',');

/**
 * The `accept` attribute for the attach control, given what this agent supports.
 *
 * Returns an empty string when neither applies — the caller must then render no
 * picker at all, because `accept=""` means the browser offers *everything*, which
 * is the opposite of what an empty capability set should produce.
 */
export function buildAttachmentAcceptAttribute(input: {
  /** The chat model declares vision input. */
  allowImages: boolean;
  /** The agent has a workspace to receive the file. */
  allowDocuments: boolean;
}): string {
  const parts: string[] = [];
  if (input.allowImages) {
    parts.push(VISION_INPUT_ACCEPT_ATTRIBUTE);
  }
  if (input.allowDocuments) {
    parts.push(DOCUMENT_INPUT_ACCEPT_ATTRIBUTE);
  }
  // Deduped because the two lists are allowed to overlap in future without the
  // picker showing a type twice.
  return [...new Set(parts.join(',').split(',').filter(Boolean))].join(',');
}
