import { describe, expect, it } from 'vitest';

import { WriteAiModelSchema } from './ai-model.schema';

const base = {
  name: 'm',
  model_id: 'llama3',
  auth_config: {},
  is_active: true,
  model_type: 'chat' as const,
  capabilities: [],
};

describe('provider and auth strategy pairing', () => {
  it('accepts ollama with none', () => {
    expect(
      WriteAiModelSchema.safeParse({ ...base, provider: 'ollama', auth_strategy: 'none' }).success,
    ).toBe(true);
  });

  it('refuses ollama with any other strategy', () => {
    const r = WriteAiModelSchema.safeParse({ ...base, provider: 'ollama', auth_strategy: 'api_key' });
    expect(r.success).toBe(false);
  });

  it('refuses none with any other provider', () => {
    const r = WriteAiModelSchema.safeParse({ ...base, provider: 'openai', auth_strategy: 'none' });
    expect(r.success).toBe(false);
  });

  it('still accepts openai with api_key', () => {
    expect(
      WriteAiModelSchema.safeParse({ ...base, provider: 'openai', auth_strategy: 'api_key' }).success,
    ).toBe(true);
  });
});
