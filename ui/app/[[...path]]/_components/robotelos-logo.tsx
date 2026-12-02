// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export function RobotelosLogo() {
  return (
    <span className="robotelosLogo" aria-label="Robotelos">
      <svg aria-hidden="true" viewBox="0 0 40 40" fill="none" xmlns="http://www.w3.org/2000/svg">
        <defs>
          <linearGradient id="robotelos-logo-gradient" x1="6" y1="6" x2="34" y2="34" gradientUnits="userSpaceOnUse">
            <stop stopColor="#7DD3FC" />
            <stop offset="1" stopColor="#22D3EE" />
          </linearGradient>
        </defs>
        <rect width="40" height="40" rx="12" fill="url(#robotelos-logo-gradient)" />
        <path d="M10 29V11H14.2L20 21.34L25.8 11H30V29H25.96V18.62L21.88 25.76H18.12L14.04 18.62V29H10Z" fill="#ffffff" />
      </svg>
      <span>ROBOTELOS</span>
    </span>
  );
}
