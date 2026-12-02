import { describe, expect, it } from 'vitest';

import {
  MAX_ATTACHMENT_TOTAL_BYTES,
  MAX_DOCUMENT_ATTACHMENT_BYTES,
  MAX_IMAGE_ATTACHMENT_BYTES,
  decideAttachment,
} from './attachment-decision.js';

// ─────────────────────────────────────────────────────────────────────────────
// One decision for "may this file be attached", covering kind AND size, because
// they were previously two checks and the size one did not exist at all: an
// upload was unbounded, read into a base64 data URL, and persisted in the
// message. A 200MB file had nothing stopping it.
//
// Pure and in the domain so the picker and the upload route enforce the SAME
// rule. A client-side-only cap is a hint; the route is the authority.
// ─────────────────────────────────────────────────────────────────────────────

const allowBoth = { allowImages: true, allowDocuments: true };

describe('decideAttachment — kind', () => {
  it('accepts an image when images are allowed', () => {
    expect(
      decideAttachment({
        mimeType: 'image/png',
        sizeBytes: 1024,
        ...allowBoth,
      }),
    ).toEqual({ accepted: true, kind: 'image' });
  });

  it('accepts a document when documents are allowed', () => {
    expect(
      decideAttachment({
        mimeType: 'application/pdf',
        sizeBytes: 1024,
        ...allowBoth,
      }),
    ).toEqual({ accepted: true, kind: 'document' });
  });

  it('refuses an image for an agent whose model has no vision', () => {
    const decision = decideAttachment({
      mimeType: 'image/png',
      sizeBytes: 1024,
      allowImages: false,
      allowDocuments: true,
    });
    expect(decision.accepted).toBe(false);
    expect(decision).toHaveProperty('reason');
    if (!decision.accepted) {
      expect(decision.reason).toContain('image');
    }
  });

  it('refuses a document for an agent with no workspace', () => {
    const decision = decideAttachment({
      mimeType: 'application/pdf',
      sizeBytes: 1024,
      allowImages: true,
      allowDocuments: false,
    });
    expect(decision.accepted).toBe(false);
    if (!decision.accepted) {
      expect(decision.reason).toContain('workspace');
    }
  });

  it('refuses a type neither list carries', () => {
    const decision = decideAttachment({
      mimeType: 'application/zip',
      sizeBytes: 1024,
      ...allowBoth,
    });
    expect(decision.accepted).toBe(false);
    if (!decision.accepted) {
      expect(decision.reason).toContain('not supported');
    }
  });
});

describe('decideAttachment — size', () => {
  it('refuses an image over the image cap, naming the limit', () => {
    const decision = decideAttachment({
      mimeType: 'image/png',
      sizeBytes: MAX_IMAGE_ATTACHMENT_BYTES + 1,
      ...allowBoth,
    });
    expect(decision.accepted).toBe(false);
    if (!decision.accepted) {
      // The user can act on "5 MB", not on "too large".
      expect(decision.reason).toMatch(/MB/);
    }
  });

  it('accepts an image exactly at the cap', () => {
    expect(
      decideAttachment({
        mimeType: 'image/png',
        sizeBytes: MAX_IMAGE_ATTACHMENT_BYTES,
        ...allowBoth,
      }).accepted,
    ).toBe(true);
  });

  // Documents are allowed to be much larger than images: an image is sent to a
  // provider with its own per-image limit, a document only has to reach storage.
  it('allows a document larger than the image cap', () => {
    expect(MAX_DOCUMENT_ATTACHMENT_BYTES).toBeGreaterThan(
      MAX_IMAGE_ATTACHMENT_BYTES,
    );
    expect(
      decideAttachment({
        mimeType: 'application/pdf',
        sizeBytes: MAX_IMAGE_ATTACHMENT_BYTES + 1,
        ...allowBoth,
      }).accepted,
    ).toBe(true);
  });

  it('refuses a document over the document cap', () => {
    const decision = decideAttachment({
      mimeType: 'application/pdf',
      sizeBytes: MAX_DOCUMENT_ATTACHMENT_BYTES + 1,
      ...allowBoth,
    });
    expect(decision.accepted).toBe(false);
  });

  it('refuses an empty file', () => {
    const decision = decideAttachment({
      mimeType: 'application/pdf',
      sizeBytes: 0,
      ...allowBoth,
    });
    expect(decision.accepted).toBe(false);
    if (!decision.accepted) {
      expect(decision.reason).toContain('empty');
    }
  });

  // The per-turn budget bounds one REQUEST; the per-file caps do not, since a
  // user can pick many files.
  it('refuses a file that would exceed the per-turn budget', () => {
    const decision = decideAttachment({
      mimeType: 'application/pdf',
      sizeBytes: 1024 * 1024,
      alreadyQueuedBytes: MAX_ATTACHMENT_TOTAL_BYTES,
      ...allowBoth,
    });
    expect(decision.accepted).toBe(false);
    if (!decision.accepted) {
      expect(decision.reason).toContain('total');
    }
  });

  it('accepts a file that fits within the remaining budget', () => {
    expect(
      decideAttachment({
        mimeType: 'application/pdf',
        sizeBytes: 1024,
        alreadyQueuedBytes: MAX_ATTACHMENT_TOTAL_BYTES - 2048,
        ...allowBoth,
      }).accepted,
    ).toBe(true);
  });

  it('names the file in the reason when one is given', () => {
    const decision = decideAttachment({
      mimeType: 'application/zip',
      sizeBytes: 10,
      fileName: 'archive.zip',
      ...allowBoth,
    });
    if (!decision.accepted) {
      // With several files picked at once, a reason that does not say which one
      // was refused is not actionable.
      expect(decision.reason).toContain('archive.zip');
    }
  });
});

describe('the caps themselves', () => {
  it('keeps the image cap within the tightest provider limit', () => {
    // Anthropic rejects an image over ~5MB; sending more fails at the provider
    // mid-turn, which is a worse experience than being told at pick time.
    expect(MAX_IMAGE_ATTACHMENT_BYTES).toBeLessThanOrEqual(5 * 1024 * 1024);
  });

  it('keeps every cap under the bucket file-size limit', () => {
    // storage.buckets.file_size_limit is 50MB for the private buckets; a file
    // over it is refused at upload after being read.
    const bucketLimit = 50 * 1024 * 1024;
    expect(MAX_DOCUMENT_ATTACHMENT_BYTES).toBeLessThan(bucketLimit);
    expect(MAX_ATTACHMENT_TOTAL_BYTES).toBeLessThanOrEqual(bucketLimit);
  });
});

describe('a refusal names its rule, so a host can translate it', () => {
  const base = {
    fileName: 'a.bin',
    allowImages: true,
    allowDocuments: true,
  };
  it.each([
    [
      { mimeType: 'application/x-msdownload', sizeBytes: 1 },
      'unsupportedType',
      { mimeType: 'application/x-msdownload' },
    ],
    [
      { mimeType: 'image/png', sizeBytes: 1, allowImages: false },
      'imagesNotSupported',
      {},
    ],
    [
      { mimeType: 'application/pdf', sizeBytes: 1, allowDocuments: false },
      'documentsNotSupported',
      {},
    ],
    [{ mimeType: 'image/png', sizeBytes: 0 }, 'empty', {}],
    [
      { mimeType: 'image/png', sizeBytes: MAX_IMAGE_ATTACHMENT_BYTES + 1 },
      'imageTooLarge',
      { limit: '5 MB' },
    ],
    [
      {
        mimeType: 'application/pdf',
        sizeBytes: MAX_DOCUMENT_ATTACHMENT_BYTES + 1,
      },
      'documentTooLarge',
      { limit: '25 MB' },
    ],
    [
      {
        mimeType: 'image/png',
        sizeBytes: 1024,
        alreadyQueuedBytes: MAX_ATTACHMENT_TOTAL_BYTES,
      },
      'totalTooLarge',
      { limit: '32 MB' },
    ],
  ] as const)('%o → %s', (input, code, params) => {
    const decision = decideAttachment({ ...base, ...input });
    expect(decision).toMatchObject({ accepted: false, code, params });
  });
});
