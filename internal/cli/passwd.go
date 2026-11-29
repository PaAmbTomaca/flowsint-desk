package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"flowsint-desk/internal/config"
	"flowsint-desk/internal/passphrase"
	"flowsint-desk/internal/run"
	"flowsint-desk/internal/store"

	"github.com/spf13/cobra"
)

var passwdCmd = &cobra.Command{
	Use:   "passwd",
	Short: "Cambia la frase de paso (restic key add + quitar la clave antigua)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		runDir, err := run.Ensure()
		if err != nil {
			return err
		}
		// frase actual (valida contra el repo antes de cambiar nada)
		se, limpiar, err := openStore(cfg, runDir)
		if err != nil {
			return err
		}
		defer limpiar()
		fmt.Println("✔ frase actual correcta")
		nueva, err := passphrase.PromptTwice(passphrase.MinLen)
		if err != nil {
			return err
		}
		newFile := filepath.Join(runDir, "restic-pass-new")
		if err := os.WriteFile(newFile, []byte(nueva), 0o600); err != nil {
			return err
		}
		defer os.Remove(newFile)
		newID, err := store.KeyAdd(se, newFile)
		if err != nil {
			return err
		}
		fmt.Println("✔ clave nueva añadida:", short(newID))
		// La segunda copia tiene sus propias claves: se le añade la nueva
		// ahora, mientras la frase antigua aún sirve para abrirla.
		espejo := ""
		if cfg.MirrorPath != "" {
			if fileExists(filepath.Join(cfg.MirrorPath, "config")) {
				seM := store.Env{Repo: cfg.MirrorPath, PassFile: se.PassFile, CacheDir: se.CacheDir}
				if id, err := store.KeyAdd(seM, newFile); err != nil {
					avisoEspejo(cfg.MirrorPath, err)
				} else {
					espejo = id
				}
			} else {
				avisoEspejo(cfg.MirrorPath, fmt.Errorf("no está conectada"))
			}
		}
		// Desde aquí la frase nueva YA vale: se actualizan primero las copias
		// locales QUE YA EXISTAN (no se crean nuevas). Si algo falla más abajo,
		// una sesión abierta sigue pudiendo guardar.
		if pf := filepath.Join(runDir, "passphrase"); fileExists(pf) {
			if err := os.WriteFile(pf, []byte(nueva), 0o600); err != nil {
				return err
			}
		}
		if err := os.WriteFile(se.PassFile, []byte(nueva), 0o600); err != nil {
			return err
		}
		// OJO: quitar claves hay que hacerlo autenticándose con la clave NUEVA;
		// restic se niega a quitar la clave que usa la sesión actual.
		seNew := store.Env{Repo: se.Repo, PassFile: newFile, CacheDir: se.CacheDir}
		if err := quitarClavesViejas(seNew, newID); err != nil {
			return err
		}
		if espejo != "" {
			seM := store.Env{Repo: cfg.MirrorPath, PassFile: newFile, CacheDir: se.CacheDir}
			if err := quitarClavesViejas(seM, espejo); err != nil {
				fmt.Fprintln(os.Stderr, "aviso: en la segunda copia la frase nueva ya vale, pero no se pudo quitar la antigua:", err)
			} else {
				fmt.Println("✔ segunda copia: frase cambiada también")
			}
		}
		// llavero: o se actualiza o se borra; dejar la frase vieja haría que el
		// siguiente `up` intente abrir el almacén con una frase que ya no vale
		if _, err := passphrase.FromKeyring(); err == nil {
			if save, _ := passphrase.AskSaveKeyring(); save {
				if err := passphrase.SaveKeyring(nueva); err != nil {
					fmt.Fprintln(os.Stderr, "aviso: no se pudo actualizar el llavero:", err)
				} else {
					fmt.Println("✔ llavero actualizado")
				}
			} else if err := passphrase.DeleteKeyring(); err != nil {
				fmt.Fprintln(os.Stderr, "aviso: el llavero conserva la frase ANTIGUA y no se pudo borrar:", err)
			} else {
				fmt.Println("✔ frase antigua borrada del llavero (se pedirá por terminal)")
			}
		}
		fmt.Println("· en tus otros equipos, la frase guardada en el llavero ya no vale: `up` te la pedirá por terminal")
		// comprobar que la nueva frase abre el repo
		se2 := store.Env{Repo: cfg.VaultPath, PassFile: newFile, CacheDir: filepath.Join(runDir, "restic-cache")}
		if _, err := store.Exists(se2); err != nil {
			return fmt.Errorf("comprobación final falló: %w", err)
		}
		fmt.Println("✔ frase cambiada y verificada contra el repositorio")
		return nil
	},
}

// quitarClavesViejas borra todas las claves del repo menos la nueva. La nueva
// se reconoce por ser la clave "actual" (con la que se ha abierto) o por su
// ID, que según la versión de restic sale completo o abreviado.
func quitarClavesViejas(seNew store.Env, newID string) error {
	keys, err := store.KeyList(seNew)
	if err != nil {
		return err
	}
	esNueva := func(k store.Key) bool {
		return k.Current || (k.ID != "" && newID != "" && (strings.HasPrefix(newID, k.ID) || strings.HasPrefix(k.ID, newID)))
	}
	hay := false
	for _, k := range keys {
		hay = hay || esNueva(k)
	}
	if !hay {
		return fmt.Errorf("no se reconoce la clave nueva en la lista de claves: no se quita ninguna (la frase nueva y la antigua valen las dos; revisa con `restic key list`)")
	}
	for _, k := range keys {
		if esNueva(k) {
			continue
		}
		if err := store.KeyRemove(seNew, k.ID); err != nil {
			return fmt.Errorf("la frase nueva ya vale, pero no se pudo quitar la clave antigua %s: %w", short(k.ID), err)
		}
		fmt.Println("✔ clave antigua eliminada:", short(k.ID))
	}
	return nil
}

func avisoEspejo(dest string, err error) {
	fmt.Fprintf(os.Stderr, "⚠ la segunda copia (%s) NO ha cambiado de frase (%v): sigue con la antigua y `up` no podrá actualizarla.\n"+
		"  Cuando esté conectada: `restic -r %s key passwd` (pide la antigua y luego la nueva).\n", dest, err, dest)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
