import { describe, expect, it } from 'vitest';

import {
  DOCUMENT_INPUT_ACCEPT_ATTRIBUTE,
  buildAttachmentAcceptAttribute,
  isSupportedDocumentInputMimeType,
} from './document-input.js';

// ─────────────────────────────────────────────────────────────────────────────
// Image input and document input are gated on DIFFERENT things, and conflating
// them is the mistake this module exists to prevent.
//
// An image goes into the model's context, so it needs a vision-capable model
// (`supportsVisionInput`). A document is written into the agent's WORKSPACE for a
// script to read, so it needs a workspace — the model never sees the bytes and
// its vision capability is irrelevant. That also sidesteps the provider question
// entirely: the DT gateway 403s `/v1/responses`, so document input via the model
// is not available regardless of what the model claims.
// ─────────────────────────────────────────────────────────────────────────────

describe('isSupportedDocumentInputMimeType', () => {
  it.each([
    'application/pdf',
    'text/plain',
    'text/markdown',
    'text/csv',
    'application/json',
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  ])('accepts %s', (mimeType) => {
    expect(isSupportedDocumentInputMimeType(mimeType)).toBe(true);
  });

  it('ignores case and parameters, as a browser may supply either', () => {
    expect(isSupportedDocumentInputMimeType('APPLICATION/PDF')).toBe(true);
    expect(isSupportedDocumentInputMimeType('text/csv; charset=utf-8')).toBe(
      true,
    );
  });

  // Not "any file": each of these would land in a workspace a sandbox executes
  // in, so the list is what a skill can actually read, not what a user might drag.
  it.each([
    'text/html',
    'image/svg+xml',
    'application/x-msdownload',
    'application/zip',
    'application/octet-stream',
    'application/x-sh',
    '',
  ])('refuses %s', (mimeType) => {
    expect(isSupportedDocumentInputMimeType(mimeType)).toBe(false);
  });

  // An image is not a document: it belongs in the model's context via the vision
  // path, and accepting it here would give one file two routes.
  it.each(['image/png', 'image/jpeg'])('refuses %s', (mimeType) => {
    expect(isSupportedDocumentInputMimeType(mimeType)).toBe(false);
  });
});

describe('DOCUMENT_INPUT_ACCEPT_ATTRIBUTE', () => {
  it('lists pdf and refuses html', () => {
    expect(DOCUMENT_INPUT_ACCEPT_ATTRIBUTE).toContain('application/pdf');
    expect(DOCUMENT_INPUT_ACCEPT_ATTRIBUTE).not.toContain('text/html');
  });
});

describe('buildAttachmentAcceptAttribute', () => {
  it('offers images only when the model has vision and the agent has no workspace', () => {
    const accept = buildAttachmentAcceptAttribute({
      allowImages: true,
      allowDocuments: false,
    });
    expect(accept).toContain('image/png');
    expect(accept).not.toContain('application/pdf');
  });

  it('offers documents only when there is a workspace but no vision', () => {
    const accept = buildAttachmentAcceptAttribute({
      allowImages: false,
      allowDocuments: true,
    });
    expect(accept).toContain('application/pdf');
    expect(accept).not.toContain('image/png');
  });

  it('offers both when both apply', () => {
    const accept = buildAttachmentAcceptAttribute({
      allowImages: true,
      allowDocuments: true,
    });
    expect(accept).toContain('image/png');
    expect(accept).toContain('application/pdf');
  });

  // Empty rather than a permissive default: an `accept` of '' means the browser
  // offers everything, so the caller must not render a picker at all in this case.
  it('is empty when neither applies', () => {
    expect(
      buildAttachmentAcceptAttribute({
        allowImages: false,
        allowDocuments: false,
      }),
    ).toBe('');
  });

  it('never lists the same type twice', () => {
    const accept = buildAttachmentAcceptAttribute({
      allowImages: true,
      allowDocuments: true,
    });
    const types = accept.split(',');
    expect(new Set(types).size).toBe(types.length);
  });
});
