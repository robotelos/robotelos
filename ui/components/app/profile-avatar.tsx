import { Avatar, AvatarFallback, AvatarImage } from '~/components/ui/avatar';

type ProfileAvatarProps = ({ displayName: string | null } | { text: string }) & {
  pictureUrl?: string | null;
  /** Classes of the frame. */
  className?: string;
  /** Classes of the letter inside it. */
  fallbackClassName?: string;
};

/**
 * A person shown as the first letter of their name. The application holds no pictures of people, so
 * the letter is all there is: pass the name of a member (`displayName`) or any other text that stands
 * for the person, such as the address of an invitation (`text`).
 */
export function ProfileAvatar(props: ProfileAvatarProps) {
  const name = 'text' in props ? props.text : props.displayName;
  // The iterator of a string yields whole code points: a letter outside the BMP is not cut in half.
  const [first] = (name ?? '').trim();

  const pictureUrl = 'pictureUrl' in props ? props.pictureUrl : undefined;

  return (
    <Avatar className={props.className}>
      {pictureUrl ? <AvatarImage src={pictureUrl} alt="" /> : null}
      <AvatarFallback className={props.fallbackClassName}>
        <span aria-hidden="true" className="font-semibold">
          {first ? first.toUpperCase() : '?'}
        </span>
      </AvatarFallback>
    </Avatar>
  );
}
