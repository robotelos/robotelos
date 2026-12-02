'use client';

import { Textarea } from '~/components/ui/textarea';

export function LabelsField(props: {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
}) {
  return (
    <Textarea
      value={props.value}
      onChange={(event) => props.onChange(event.target.value)}
      rows={4}
      placeholder={props.placeholder ?? 'team=platform\nstage=dev\nowner=ai'}
    />
  );
}
