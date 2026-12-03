import { describe, expect, it } from 'vitest';

import { authStrategyForProvider } from './model-form-state';

describe('authStrategyForProvider', () => {
  it('picks none for ollama', () => {
    expect(authStrategyForProvider('ollama', 'api_key')).toBe('none');
  });
  it('restores api_key when leaving ollama', () => {
    expect(authStrategyForProvider('openai', 'none')).toBe('api_key');
  });
  it('keeps another strategy of a non-ollama provider', () => {
    expect(authStrategyForProvider('aws', 'iam')).toBe('iam');
  });
});
