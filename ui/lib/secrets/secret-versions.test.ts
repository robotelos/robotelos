// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { ControlApiError } from '@robotelos/control-api';
import { describe, expect, it } from 'vitest';

import { secretIdOf, stateName, toVersionsView } from './secret-versions';

describe('stateName', () => {
  it('strips the wire prefix as the CLI does', () => {
    expect(stateName('SECRET_VERSION_STATE_GRANTED')).toBe('GRANTED');
    expect(stateName('SECRET_VERSION_STATE_PENDING')).toBe('PENDING');
    expect(stateName('SECRET_VERSION_STATE_REVOKED')).toBe('REVOKED');
    expect(stateName('SECRET_VERSION_STATE_UNRESOLVED')).toBe('UNRESOLVED');
  });

  it('names a missing state UNSPECIFIED', () => {
    expect(stateName(undefined)).toBe('UNSPECIFIED');
  });
});

describe('secretIdOf', () => {
  it('takes the id segment of a reference of the kind', () => {
    expect(secretIdOf('secret://models/m1', 'secret://models/')).toBe('m1');
    expect(secretIdOf('secret://mcp-bindings/b1', 'secret://mcp-bindings/')).toBe('b1');
  });

  it('is undefined for a missing reference, another kind or a nested id', () => {
    expect(secretIdOf(undefined, 'secret://models/')).toBeUndefined();
    expect(secretIdOf('secret://mcp-bindings/b1', 'secret://models/')).toBeUndefined();
    expect(secretIdOf('secret://models/a/b', 'secret://models/')).toBeUndefined();
    expect(secretIdOf('secret://models/', 'secret://models/')).toBeUndefined();
  });
});

describe('toVersionsView', () => {
  it('maps the versions with their state names', () => {
    const view = toVersionsView({ id: 'm1', versions: [{ versionId: 'v1', environment: 'dev', state: 'SECRET_VERSION_STATE_PENDING' }] });
    expect(view).toEqual({ kind: 'versions', versions: [{ versionId: 'v1', environment: 'dev', state: 'PENDING' }] });
  });

  it('is empty for no versions', () => {
    expect(toVersionsView({ id: 'm1' })).toEqual({ kind: 'empty' });
  });

  it('is empty for NOT_FOUND (no granted version) and for a refusal to read', () => {
    expect(toVersionsView(new ControlApiError(404, 'no secret has this id'))).toEqual({ kind: 'empty' });
    expect(toVersionsView(new ControlApiError(403, 'permission denied'))).toEqual({ kind: 'empty' });
  });

  it('passes any other failure on', () => {
    const failure = new ControlApiError(500, 'boom');
    expect(() => toVersionsView(failure)).toThrow(failure);
  });
});
