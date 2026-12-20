import { type ReactNode, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Link, useNavigate, useSearchParams } from "react-router";
import { Trans, useLingui } from "@lingui/react/macro";
import { HttpError, post } from "@/lib/api";
import { BrandMark } from "@/components/BrandMark";
import {
  BevelButton,
  RetroInput,
  Window,
  retroToast,
} from "@/components/retro";

// Forgot / reset password. Same centered Window chrome as LoginPage and
// RegisterPage. The backend answers /auth/forgot-password the same way for any
// email, so the page only ever shows one confirmation.

const linkClass =
  "font-semibold text-accent-blue-deep underline-offset-2 hover:underline";

const alertClass =
  "border-2 border-danger bg-danger-bg px-sp-3 py-sp-2 text-13 font-semibold text-danger";

function AuthWindow({
  title,
  children,
}: {
  title: ReactNode;
  children: ReactNode;
}) {
  return (
    <main className="grid min-h-dvh place-items-center p-sp-4">
      <Window
        title={title}
        className="w-full max-w-[400px]"
        bodyClassName="grid gap-sp-4 p-sp-5"
      >
        <div className="text-center">
          <BrandMark />
        </div>
        {children}
        <p className="text-center text-13 text-fg-muted">
          <Link to="/login" className={linkClass}>
            <Trans>Back to log in</Trans>
          </Link>
        </p>
      </Window>
    </main>
  );
}

const forgotSchema = z.object({ email: z.email() });

export function ForgotPasswordPage() {
  const { t } = useLingui();
  const [sent, setSent] = useState(false);
  const [failed, setFailed] = useState(false);
  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<z.infer<typeof forgotSchema>>({
    resolver: zodResolver(forgotSchema),
  });

  const onSubmit = handleSubmit(async (values) => {
    setFailed(false);
    try {
      await post("/auth/forgot-password", values);
      setSent(true);
    } catch {
      setFailed(true);
    }
  });

  return (
    <AuthWindow title={<Trans>Reset password</Trans>}>
      {sent ? (
        <p role="status" className="text-13">
          <Trans>
            If an account exists for that email, a reset link is on its way. It
            works for one hour.
          </Trans>
        </p>
      ) : (
        <form onSubmit={onSubmit} className="grid gap-sp-4" noValidate>
          <p className="text-13 text-fg-muted">
            <Trans>
              Enter your email and we'll send you a link to choose a new
              password.
            </Trans>
          </p>
          {failed && (
            <p role="alert" className={alertClass}>
              <Trans>Couldn't send the link. Try again in a minute.</Trans>
            </p>
          )}
          <RetroInput
            label={<Trans>Email</Trans>}
            type="email"
            mono
            autoComplete="email"
            error={errors.email && t`Enter a valid email address.`}
            {...register("email")}
          />
          <BevelButton
            type="submit"
            variant="primary"
            disabled={isSubmitting}
            className="justify-center py-[9px]"
          >
            <Trans>Send reset link</Trans>
          </BevelButton>
        </form>
      )}
    </AuthWindow>
  );
}

const resetSchema = z
  .object({
    // 72 = bcrypt's cap (bytes; chars is close enough client-side).
    password: z.string().min(8).max(72),
    confirm: z.string().min(1),
  })
  .refine((v) => v.password === v.confirm, {
    path: ["confirm"],
    message: "mismatch",
  });

export function ResetPasswordPage() {
  const navigate = useNavigate();
  const { t } = useLingui();
  const [searchParams] = useSearchParams();
  const token = searchParams.get("token") ?? "";
  const [invalid, setInvalid] = useState(token === "");
  const [failed, setFailed] = useState(false);
  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<z.infer<typeof resetSchema>>({
    resolver: zodResolver(resetSchema),
  });

  const onSubmit = handleSubmit(async (values) => {
    setFailed(false);
    try {
      await post("/auth/reset-password", { token, password: values.password });
      retroToast.success(t`Password changed. Log in with your new password.`);
      navigate("/login");
    } catch (err) {
      if (err instanceof HttpError && err.status === 400) setInvalid(true);
      else setFailed(true);
    }
  });

  return (
    <AuthWindow title={<Trans>Choose a new password</Trans>}>
      {invalid ? (
        <p role="alert" className={alertClass}>
          <Trans>This reset link is invalid, used or expired.</Trans>{" "}
          <Link
            to="/forgot-password"
            className="underline underline-offset-2 hover:no-underline"
          >
            <Trans>Request a new link</Trans>
          </Link>
        </p>
      ) : (
        <form onSubmit={onSubmit} className="grid gap-sp-4" noValidate>
          {failed && (
            <p role="alert" className={alertClass}>
              <Trans>Couldn't change the password. Try again.</Trans>
            </p>
          )}
          <RetroInput
            label={<Trans>New password</Trans>}
            type="password"
            mono
            autoComplete="new-password"
            error={errors.password && t`Use 8 to 72 characters.`}
            {...register("password")}
          />
          <RetroInput
            label={<Trans>Confirm password</Trans>}
            type="password"
            mono
            autoComplete="new-password"
            error={errors.confirm && t`Passwords don't match.`}
            {...register("confirm")}
          />
          <BevelButton
            type="submit"
            variant="primary"
            disabled={isSubmitting}
            className="justify-center py-[9px]"
          >
            <Trans>Set new password</Trans>
          </BevelButton>
        </form>
      )}
    </AuthWindow>
  );
}
