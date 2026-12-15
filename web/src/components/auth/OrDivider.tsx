/** The "or" line between sign-in choices: the provider buttons above, email below. */
export function OrDivider() {
  return (
    <div className="relative py-1">
      <div className="absolute inset-0 flex items-center">
        <div className="w-full border-t border-gray-200 dark:border-gray-700" />
      </div>
      <div className="relative flex justify-center">
        <span className="bg-card px-2 text-xs text-gray-400 uppercase">or</span>
      </div>
    </div>
  )
}
