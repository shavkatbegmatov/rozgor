export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';

const base =
  'inline-flex min-h-11 items-center justify-center gap-2 rounded-xl px-4 text-[15px] font-medium ' +
  'transition-colors duration-150 select-none disabled:cursor-not-allowed disabled:opacity-55';

const variants: Record<ButtonVariant, string> = {
  primary: 'bg-accent text-accent-ink hover:brightness-[1.06] active:brightness-95',
  secondary: 'bg-surface text-ink border border-line hover:bg-surface-muted',
  ghost: 'text-link hover:bg-accent-soft',
  danger: 'bg-surface text-danger border border-line hover:bg-surface-muted',
};

/** Shared by <Button>, <LinkButton> and router <Link>s styled as buttons. Min height 44 px. */
export function buttonClass(variant: ButtonVariant = 'primary', block = false, extra = ''): string {
  return `${base} ${variants[variant]} ${block ? 'w-full' : ''} ${extra}`.trim();
}
