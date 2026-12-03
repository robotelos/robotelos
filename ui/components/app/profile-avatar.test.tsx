import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';

import { ProfileAvatar } from './profile-avatar';

const letter = (html: string) => {
  let previous: string;
  let current = html;
  do {
    previous = current;
    current = current.replace(/<[^>]+>/g, '');
  } while (current !== previous);
  return current;
};

describe('ProfileAvatar', () => {
  it('shows the first letter of the display name, in upper case', () => {
    expect(letter(renderToStaticMarkup(<ProfileAvatar displayName="ada Lovelace" />))).toBe('A');
  });

  it('shows the first letter of a text, such as the e-mail address of an invitation', () => {
    expect(letter(renderToStaticMarkup(<ProfileAvatar text="grace@example.test" />))).toBe('G');
  });

  it('skips leading spaces and keeps a letter outside ASCII whole', () => {
    expect(letter(renderToStaticMarkup(<ProfileAvatar displayName="  élodie" />))).toBe('É');
    expect(letter(renderToStaticMarkup(<ProfileAvatar displayName="𝒳avier" />))).toBe('𝒳');
  });

  it('shows a question mark when there is no name', () => {
    expect(letter(renderToStaticMarkup(<ProfileAvatar displayName={null} />))).toBe('?');
    expect(letter(renderToStaticMarkup(<ProfileAvatar text="   " />))).toBe('?');
  });

  it('passes the classes of the frame and of the letter on', () => {
    const html = renderToStaticMarkup(<ProfileAvatar displayName="Ada" className="rounded-md" fallbackClassName="border" />);
    expect(html).toMatch(/data-slot="avatar"[^>]*class="[^"]*rounded-md/);
    expect(html).toMatch(/data-slot="avatar-fallback"[^>]*class="[^"]*border/);
  });
});
