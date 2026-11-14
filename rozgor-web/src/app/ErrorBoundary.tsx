import { Component, type ErrorInfo, type ReactNode } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { House, RotateCw, TriangleAlert } from 'lucide-react';
import { useT } from '../i18n/context';
import { Button } from '../ui/Button';

interface BoundaryProps {
  children: ReactNode;
  /** A change (e.g. the route) clears the error, so leaving the broken screen recovers. */
  resetKey: unknown;
  fallback: (reset: () => void) => ReactNode;
}

class Boundary extends Component<BoundaryProps, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override componentDidCatch(error: unknown, info: ErrorInfo) {
    console.error('[rozgor] screen crashed', error, info.componentStack);
  }

  override componentDidUpdate(prev: BoundaryProps) {
    if (this.state.failed && prev.resetKey !== this.props.resetKey) this.setState({ failed: false });
  }

  reset = () => this.setState({ failed: false });

  override render() {
    return this.state.failed ? this.props.fallback(this.reset) : this.props.children;
  }
}

/**
 * Catches a rendering error so one broken screen never leaves a blank page: a calm message with
 * "reload" and "go home". Must sit inside the router.
 */
export function AppErrorBoundary({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  return (
    <Boundary
      resetKey={pathname}
      fallback={(reset) => (
        <CrashScreen
          onHome={() => {
            void navigate('/', { replace: true });
            reset();
          }}
        />
      )}
    >
      {children}
    </Boundary>
  );
}

function CrashScreen({ onHome }: { onHome: () => void }) {
  const { t } = useT();
  return (
    <div className="flex min-h-[60dvh] items-center justify-center px-4 py-10">
      <div role="alert" className="flex max-w-sm flex-col items-center gap-4 text-center">
        <TriangleAlert size={36} className="text-ink-muted" aria-hidden="true" />
        <h1 className="text-[20px] font-semibold">{t('crash.title')}</h1>
        <p className="text-ink-muted">{t('crash.body')}</p>
        <div className="flex w-full flex-col gap-2">
          <Button block onClick={() => window.location.reload()} icon={<RotateCw size={18} aria-hidden="true" />}>
            {t('crash.reload')}
          </Button>
          <Button variant="secondary" block onClick={onHome} icon={<House size={18} aria-hidden="true" />}>
            {t('crash.home')}
          </Button>
        </div>
      </div>
    </div>
  );
}
