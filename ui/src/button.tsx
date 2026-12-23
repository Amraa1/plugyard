import type { ComponentProps } from "react"
import { Slot } from "@radix-ui/react-slot"
import { cva, type VariantProps } from "class-variance-authority"
import { clsx } from "clsx"
import { twMerge } from "tailwind-merge"

// Adapted from the shadcn/ui Button (MIT), limited to the shell's controls.
const buttonVariants = cva(
  "inline-flex shrink-0 items-center rounded-md text-sm font-medium transition-colors hover:bg-[var(--hover)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent)] [&_svg]:size-4",
  {
    variants: {
      size: {
        icon: "size-8 justify-center",
        nav: "h-9 gap-3 px-3",
      },
    },
    defaultVariants: { size: "icon" },
  },
)

export function Button({ asChild, size, className, ...props }: ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & { asChild?: boolean }) {
  const Component = asChild ? Slot : "button"
  return <Component className={twMerge(clsx(buttonVariants({ size }), className))} {...props} />
}
