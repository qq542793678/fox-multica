import { cn } from "../../lib/utils";

interface MulticaWordmarkProps extends Omit<React.ComponentProps<"span">, "title"> {
  /**
   * Kept for call-site compatibility with the previous drawn wordmark, where
   * the letters animated in. The text mark renders immediately.
   */
  writeDelayMs?: number;
  /** Accessible name for the product wordmark. */
  title?: string;
}

/**
 * The 天灵灵 wordmark. Rendered as text rather than the upstream drawn SVG so
 * the product name can change without redrawing letter paths. Size follows the
 * caller's font-size class; colour follows `currentColor`.
 */
export function MulticaWordmark({
  writeDelayMs,
  title = "天灵灵",
  className,
  ...props
}: MulticaWordmarkProps) {
  void writeDelayMs;
  return (
    <span
      role="img"
      aria-label={title}
      className={cn(
        "inline-flex shrink-0 select-none items-center whitespace-nowrap font-semibold leading-none tracking-[0.12em] text-[1em]",
        className,
      )}
      {...props}
    >
      天灵灵
    </span>
  );
}
