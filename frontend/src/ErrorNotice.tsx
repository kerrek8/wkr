import { useEffect, useRef } from 'react';

type Props = {
  message: string;
  className?: string;
};

export function ErrorNotice({ message, className = '' }: Props) {
  const notice = useRef<HTMLParagraphElement>(null);

  useEffect(() => {
    if (!message) return;
    const element = notice.current;
    if (!element) return;
    element.scrollIntoView({ block: 'nearest' });
    element.focus({ preventScroll: true });
  }, [message]);

  if (!message) return null;
  return <p ref={notice} className={`error ${className}`.trim()} role="alert" tabIndex={-1}>{message}</p>;
}
