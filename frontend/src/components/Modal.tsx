import { ReactNode, useEffect, useId, useRef } from "react";
import { useEscape } from "./useEscape";

const focusable =
  'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/**
 * Accessible modal dialog: labelled by its title, focus moves inside on open
 * (to the first footer button — by convention the safe choice), Tab cycles
 * within the dialog, and focus returns to where it was on close.
 *
 * Escape: when onEscape is given it is called (callers map it to the safe
 * answer, e.g. decline/skip); without it Escape does nothing. Either way the
 * key is swallowed so app-wide shortcuts do not act behind the dialog.
 */
export function Modal({
  title,
  children,
  footer,
  onEscape,
}: {
  title: string;
  children: ReactNode;
  footer: ReactNode;
  onEscape?: () => void;
}) {
  const titleId = useId();
  const cardRef = useRef<HTMLDivElement>(null);
  const footerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const first =
      footerRef.current?.querySelector<HTMLElement>(focusable) ??
      cardRef.current?.querySelector<HTMLElement>(focusable) ??
      cardRef.current;
    first?.focus();
    return () => {
      if (previous && previous.isConnected) previous.focus();
    };
  }, []);

  useEscape(onEscape ?? null);

  const trapTab = (e: React.KeyboardEvent) => {
    if (e.key !== "Tab" || !cardRef.current) return;
    const items = Array.from(cardRef.current.querySelectorAll<HTMLElement>(focusable));
    if (items.length === 0) {
      e.preventDefault();
      return;
    }
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement;
    if (e.shiftKey && (active === first || !cardRef.current.contains(active))) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && (active === last || !cardRef.current.contains(active))) {
      e.preventDefault();
      first.focus();
    }
  };

  return (
    <div className="modal-overlay">
      <div
        className="modal-card"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        ref={cardRef}
        onKeyDown={trapTab}
      >
        <h3 className="modal-title" id={titleId}>
          {title}
        </h3>
        <div className="modal-body">{children}</div>
        <div className="modal-footer" ref={footerRef}>
          {footer}
        </div>
      </div>
    </div>
  );
}
