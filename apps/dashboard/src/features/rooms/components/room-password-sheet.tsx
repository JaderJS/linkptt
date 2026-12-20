import { useEffect, useState, type FormEvent } from "react";
import { KeyRound, LoaderCircle } from "lucide-react";

import { Button } from "#/components/ui/button";
import { Input } from "#/components/ui/input";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "#/components/ui/sheet";
import type { RoomResponse } from "#/lib/api/linkptt.types";
import { useSetRoomPasswordMutation } from "../hooks/use.rooms.mutations";

type RoomPasswordSheetProps = {
  room: RoomResponse | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSaved: (roomName: string) => void;
};

export function RoomPasswordSheet({
  room,
  open,
  onOpenChange,
  onSaved,
}: RoomPasswordSheetProps) {
  const mutation = useSetRoomPasswordMutation();

  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");

  // biome-ignore lint/correctness/useExhaustiveDependencies: <explanation>
  useEffect(() => {
    if (!open) return;

    setPassword("");
    setConfirmation("");
    mutation.reset();
  }, [open, room?.id, mutation.reset]);

  const passwordBytes = new TextEncoder().encode(password).byteLength;
  const passwordTooLong = passwordBytes > 1024;
  const passwordsMatch = password === confirmation;

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    if (!room || !password || !passwordsMatch || passwordTooLong) {
      return;
    }

    mutation.mutate(
      {
        roomId: room.id,
        password,
      },
      {
        onSuccess: () => {
          onSaved(room.name);

          setPassword("");
          setConfirmation("");

          onOpenChange(false);
        },
      },
    );
  }

  function handleOpenChange(nextOpen: boolean) {
    if (!nextOpen && mutation.isPending) {
      return;
    }

    onOpenChange(nextOpen);
  }

  return (
    <Sheet open={open} onOpenChange={handleOpenChange}>
      <SheetContent side="right" className="w-full sm:max-w-md">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <KeyRound className="size-5" />
            Senha da sala
          </SheetTitle>

          <SheetDescription>
            {room
              ? `Configure ou substitua a senha de ${room.name}.`
              : "Configure a senha da sala."}
          </SheetDescription>
        </SheetHeader>

        {room && (
          <form
            className="flex flex-1 flex-col gap-5 px-4 pb-4"
            onSubmit={handleSubmit}
          >
            <div className="flex flex-col gap-2">
              <label htmlFor="room-password" className="text-sm font-medium">
                Nova senha
              </label>

              <Input
                id="room-password"
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                placeholder="Digite a senha"
                maxLength={1024}
                required
                disabled={mutation.isPending}
              />
            </div>

            <div className="flex flex-col gap-2">
              <label
                htmlFor="room-password-confirmation"
                className="text-sm font-medium"
              >
                Confirmar senha
              </label>

              <Input
                id="room-password-confirmation"
                type="password"
                autoComplete="new-password"
                value={confirmation}
                onChange={(event) => setConfirmation(event.target.value)}
                placeholder="Digite novamente a senha"
                maxLength={1024}
                required
                disabled={mutation.isPending}
              />
            </div>

            <p className="text-xs text-muted-foreground">
              A senha diferencia maiúsculas, minúsculas e espaços. Ela será
              armazenada somente como hash Argon2id.
            </p>

            {passwordTooLong && (
              <p role="alert" className="text-sm text-destructive">
                A senha ultrapassa o limite de 1024 bytes.
              </p>
            )}

            {confirmation.length > 0 && !passwordsMatch && (
              <p role="alert" className="text-sm text-destructive">
                As senhas não coincidem.
              </p>
            )}

            {mutation.isError && (
              <div
                role="alert"
                className="rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive"
              >
                {mutation.error.message}
              </div>
            )}

            <SheetFooter className="mt-auto px-0 pb-0">
              <Button
                type="button"
                variant="outline"
                onClick={() => handleOpenChange(false)}
                disabled={mutation.isPending}
              >
                Cancelar
              </Button>

              <Button
                type="submit"
                disabled={
                  !password ||
                  !passwordsMatch ||
                  passwordTooLong ||
                  mutation.isPending
                }
              >
                {mutation.isPending ? (
                  <LoaderCircle className="size-4 animate-spin" />
                ) : (
                  <KeyRound className="size-4" />
                )}
                Salvar senha
              </Button>
            </SheetFooter>
          </form>
        )}
      </SheetContent>
    </Sheet>
  );
}
