import { useState, type InputHTMLAttributes, type ReactNode, type Ref } from "react";
import { Icon } from "../shared/icons";

/** Field is one input of a form with its label, and what is wrong with it
 * below. A password can be shown while it is typed. */
export function Field({ id, label, hint, error, inputRef, ...input }: {
  id: string; label: string; hint?: ReactNode; error?: string; inputRef?: Ref<HTMLInputElement>;
} & InputHTMLAttributes<HTMLInputElement>) {
  const secret = input.type === "password";
  const [shown, setShown] = useState(false);
  const about = [hint ? id + "-hint" : "", error ? id + "-error" : ""].filter(Boolean).join(" ") || undefined;
  return (
    <div className={"fld" + (error ? " bad" : "")}>
      <label htmlFor={id}>{label}</label>
      {hint && <p className="muted small" id={id + "-hint"}>{hint}</p>}
      <span className={secret ? "fld-secret" : undefined}>
        <input {...input} id={id} ref={inputRef} className={"field" + (input.className ? " " + input.className : "")} type={secret && shown ? "text" : input.type || "text"}
          aria-invalid={!!error} aria-describedby={about} />
        {secret && (
          <button type="button" className="fld-eye" onClick={() => setShown(!shown)} aria-label={shown ? "Hide the password" : "Show the password"} aria-pressed={shown}>
            <Icon name={shown ? "eyeOff" : "eye"} />
          </button>
        )}
      </span>
      {error && <p className="fld-error" id={id + "-error"}>{error}</p>}
    </div>
  );
}
