import { useState, type InputHTMLAttributes } from "react";
import { EyeIcon, EyeOffIcon } from "../Icons";

/** Input kata sandi dengan tombol tampilkan/sembunyikan (gaya .pw-input yang sudah ada). */
export function PasswordInput({ label, ...props }: InputHTMLAttributes<HTMLInputElement> & { label: string }) {
  const [show, setShow] = useState(false);
  return (
    <div className="pw-input">
      <input {...props} type={show ? "text" : "password"} />
      <button
        type="button"
        className="pw-input__toggle"
        aria-label={show ? `Sembunyikan ${label}` : `Tampilkan ${label}`}
        aria-pressed={show}
        onClick={() => setShow((s) => !s)}
      >
        {show ? <EyeOffIcon /> : <EyeIcon />}
      </button>
    </div>
  );
}
