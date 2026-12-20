import { useState } from "react"
import { Check, Copy, KeyRound } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"

// Shown once, right after an account is made or a password is reset. Sunrise Cash has no
// email to send a reset link to, so this code is the only way back in.
export function RecoveryCode({ code, onDone }: { code: string; onDone: () => void }) {
  const [copied, setCopied] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(code)
      setCopied(true)
      setTimeout(() => setCopied(false), 2500)
    } catch {
      // clipboard may be blocked; the code is on screen to write down
    }
  }

  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-5 px-5 py-10">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <KeyRound className="size-4" /> Save your recovery code
          </CardTitle>
          <CardDescription>
            If you forget your password, this code is the only way back in. Sunrise Cash cannot send a reset email.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4">
          <p aria-label="Recovery code" className="rounded-lg bg-muted px-4 py-4 text-center font-mono text-xl font-semibold tracking-wider break-all select-all">
            {code}
          </p>
          <Button type="button" variant="outline" className="h-11" onClick={() => void copy()}>
            {copied ? <Check /> : <Copy />} {copied ? "Copied" : "Copy code"}
          </Button>
          <Alert>
            <AlertTitle>Write it down or keep it somewhere safe</AlertTitle>
            <AlertDescription>
              For example in a password manager or a private note. It will not be shown again. Anyone who has it can
              change your password.
            </AlertDescription>
          </Alert>
          <Button type="button" className="h-11 text-base" onClick={onDone}>
            I saved it
          </Button>
        </CardContent>
      </Card>
    </main>
  )
}
