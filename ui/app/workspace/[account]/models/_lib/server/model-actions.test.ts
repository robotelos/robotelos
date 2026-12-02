// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

const deleteApiModel = vi.fn();
vi.mock('server-only', () => ({}));
vi.mock('./model-api', () => ({ deleteApiModel }));

const { ControlApiError } = await import('~/lib/control-api');
const { deleteModelAction } = await import('./model-actions');

beforeEach(() => {
  deleteApiModel.mockReset();
});

// An agent release that pins the model makes the API answer FAILED_PRECONDITION (HTTP 400, gRPC code 9): the page
// tells the person that an agent uses the model and to archive it instead.
describe('deleting a model that an agent pins', () => {
  it('returns the reason in_use_by_agents with a sentence that says an agent uses the model and to archive it', async () => {
    deleteApiModel.mockImplementation(async () => { throw new ControlApiError(400, 'an agent release uses this model: archive it instead of deleting it', [], 9); });
    const result = await deleteModelAction('acc', 'm1', 3);
    expect(result).toMatchObject({ success: false, reason: 'in_use_by_agents' }); 
    expect(result).toMatchObject({ message: expect.stringMatching(/uses this model; archive it instead/i) });
  });

  it('keeps the message of any other refusal', async () => {
    deleteApiModel.mockImplementation(async () => { throw new ControlApiError(404, 'model not found'); });
    expect(await deleteModelAction('acc', 'm1', 3)).toEqual({ success: false, message: 'model not found' });
  });
});
