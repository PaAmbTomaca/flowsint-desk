package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"flowsint-desk/internal/config"
	"flowsint-desk/internal/passphrase"
	"flowsint-desk/internal/run"
	"flowsint-desk/internal/secrets"
	"flowsint-desk/internal/session"
	"flowsint-desk/internal/snap"
	"flowsint-desk/internal/store"

	"github.com/spf13/cobra"
)

var initVault string

// expandPath resuelve $VARS y un ~ inicial (en el prompt no hay shell que lo
// expanda) y devuelve una ruta absoluta.
func expandPath(p string) (string, error) {
	p = os.ExpandEnv(strings.TrimSpace(p))
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return filepath.Abs(p)
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Configura el almacén (pCloud); crea el repo restic y el primer snapshot, o se conecta al que ya existe",
	Long: `En el primer equipo crea el repositorio restic en el almacén, genera los
secretos de Flowsint y guarda un primer snapshot vacío.

En un segundo equipo (el almacén ya tiene repositorio y snapshots) NO crea
nada: solo guarda la ruta en la configuración, comprueba la frase de paso y
ofrece recordarla en el llavero. Los datos se recuperan con "up".`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		// ruta del almacén
		vault := initVault
		if vault == "" {
			vault = suggestedVault(cfg.VaultPath)
			fmt.Fprintf(os.Stderr, "Ruta del almacén (pCloud) [%s]: ", vault)
			if line := passphrase.ReadLine(); line != "" {
				vault = line
			}
		}
		return runInit(cfg, vault)
	},
}

// runInit configura el almacén en vault: lo crea (primer equipo) o conecta
// este equipo al que ya existe (segundo equipo). Lo usan `init` y `setup`.
func runInit(cfg *config.Config, vault string) error {
	var err error
	if vault, err = expandPath(vault); err != nil {
		return err
	}
	runDir, err := run.Ensure()
	if err != nil {
		return err
	}
	// Con una sesión abierta, init pisaría su frase, sus secretos y su
	// directorio de volcado: la sesión no podría volver a guardar.
	if s, err := session.Read(runDir); err == nil && s.Alive() {
		return fmt.Errorf("hay una sesión abierta (pid %d): ciérrala con `flowsint-desk down` antes de configurar el almacén", s.PID)
	}
	// ¿el almacén ya tiene repositorio? (segundo equipo, o init repetido)
	existente := false
	if st, err := os.Stat(filepath.Join(vault, "config")); err == nil && !st.IsDir() {
		existente = true
	}
	if !existente {
		// Crear un almacén NUEVO es lo correcto solo la primera vez. Si este
		// equipo ya usaba uno y ahora no se ve (pCloud sin montar o a medio
		// sincronizar), crear otro vacío en su sitio taparía los datos.
		if motivos := yaHabiaAlmacen(cfg, vault); len(motivos) > 0 {
			if err := confirmarAlmacenNuevo(vault, motivos); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(vault, 0o700); err != nil {
			return fmt.Errorf("creando almacén %s: %w", vault, err)
		}
	}
	// la configuración se guarda cuando el almacén se ha abierto o creado,
	// no antes: un init que falla no deja apuntando a una ruta sin validar
	guardarCfg := func() error {
		if err := config.Update(func(c *config.Config) { c.VaultPath = vault }); err != nil {
			return err
		}
		cfg.VaultPath = vault
		fmt.Println("✔ configuración guardada en", cfg.Path, "(sin secretos)")
		return nil
	}
	// fichero de frase propio de este proceso (como el resto de comandos)
	passFile := filepath.Join(runDir, fmt.Sprintf("restic-pass.%d", os.Getpid()))
	se := store.Env{Repo: vault, PassFile: passFile, CacheDir: filepath.Join(runDir, "restic-cache")}
	host, _ := os.Hostname()
	boot, _ := run.BootID()

	var pass string
	if existente {
		fmt.Println("· el almacén ya tiene un repositorio restic: no se crea uno nuevo")
		if pass, err = passphrase.Prompt("Frase de paso del almacén existente", 1); err != nil {
			return err
		}
	} else {
		if pass, err = passphrase.PromptTwice(passphrase.MinLen); err != nil {
			return err
		}
	}
	if err := os.WriteFile(passFile, []byte(pass), 0o600); err != nil {
		return err
	}
	// restic-pass es solo para este proceso: no sobrevive a init, acabe
	// bien o mal (la copia `passphrase` solo se escribe al final, si todo fue bien)
	defer os.Remove(passFile)

	if existente {
		if _, err := store.Exists(se); err != nil {
			return fmt.Errorf("no se pudo abrir el almacén existente: %w", err)
		}
		snaps, err := store.Snapshots(se)
		if err != nil {
			return err
		}
		if len(snaps) > 0 {
			// NUNCA un snapshot "init" nuevo encima de datos: `up` restaura el
			// último snapshot, y uno vacío con secretos nuevos taparía todo.
			last := snaps[len(snaps)-1]
			fmt.Printf("✔ frase correcta · %d snapshots en el almacén (último: %s, %s, host %s)\n",
				len(snaps), last.ShortID, last.Time.Local().Format("2006-01-02 15:04"), last.Host)
			if err := guardarCfg(); err != nil {
				return err
			}
			if err := finishInit(runDir, pass); err != nil {
				return err
			}
			fmt.Println("✔ equipo conectado al almacén existente (no se ha creado ni modificado nada en él). Siguiente paso: `flowsint-desk up`")
			return nil
		}
		// Puede ser un init que se quedó a medias... o un almacén cuyos
		// snapshots aún no han terminado de sincronizar. Un snapshot vacío
		// nuevo pasaría a ser "el último" y taparía los de verdad.
		if err := confirmarAlmacenNuevo(vault, []string{"el repositorio existe pero no se ve ningún snapshot (¿pCloud ha terminado de sincronizar?)"}); err != nil {
			return err
		}
		fmt.Println("· el repositorio existe pero no tiene snapshots: se completa el init")
	} else {
		creado, err := store.Init(se)
		if err != nil {
			return err
		}
		if !creado {
			return fmt.Errorf("restic dice que en %s ya hay un repositorio aunque no se ve su fichero config: revisa que pCloud haya terminado de sincronizar y repite `flowsint-desk init`", vault)
		}
		fmt.Println("✔ repositorio restic creado en", vault)
	}
	if err := guardarCfg(); err != nil {
		return err
	}

	// secretos internos en tmpfs (viajarán cifrados dentro del snapshot)
	sec, err := secrets.Generate()
	if err != nil {
		return err
	}
	secFile := filepath.Join(runDir, "secrets.env")
	if err := secrets.WriteEnv(secFile, sec); err != nil {
		return err
	}
	// los secretos ya van cifrados en el snapshot: su copia en claro no se
	// queda en la tmpfs, acabe init bien o mal (`up` los restaura él mismo)
	defer func() {
		_ = os.Remove(secFile)
		_ = os.RemoveAll(filepath.Join(runDir, "staging"))
	}()
	fmt.Println("✔ secretos de Flowsint generados en tmpfs (0600)")

	// primer snapshot vacío (secrets.env + manifest init)
	staging := filepath.Join(runDir, "staging")
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return err
	}
	secB, err := os.ReadFile(secFile)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(staging, "secrets.env"), secB, 0o600); err != nil {
		return err
	}
	h, err := snap.SHA256File(filepath.Join(staging, "secrets.env"))
	if err != nil {
		return err
	}
	m := snap.Manifest{
		Version: snap.Version, Kind: "init",
		Created: time.Now().UTC().Format(time.RFC3339),
		Host:    host, BootID: boot,
		SHA256: map[string]string{"secrets.env": h},
	}
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(staging, "manifest.json"), mb, 0o600); err != nil {
		return err
	}
	id, err := store.Backup(se, staging, map[string]string{"host": host, "boot": short(boot), "tipo": "init"})
	if err != nil {
		return err
	}
	fmt.Printf("✔ primer snapshot creado: %s (vacío: solo secretos)\n", short(id))
	if err := finishInit(runDir, pass); err != nil {
		return err
	}
	fmt.Println("✔ init listo. Siguiente paso: `flowsint-desk up`")
	return nil
}

// yaHabiaAlmacen devuelve los indicios de que este equipo ya trabajaba con un
// almacén (o de que la ruta no está vacía). Vacío = primera vez de verdad.
func yaHabiaAlmacen(cfg *config.Config, vault string) []string {
	var m []string
	if _, err := passphrase.FromKeyring(); err == nil {
		m = append(m, "este equipo ya tiene una frase de paso guardada en el llavero")
	}
	if cfg.LastForget != "" || cfg.LastVerify != "" || cfg.LastMirror != "" {
		m = append(m, "la configuración de este equipo ya ha trabajado con un almacén ("+cfg.VaultPath+")")
	}
	if entries, err := os.ReadDir(vault); err == nil && len(entries) > 0 {
		m = append(m, "la carpeta "+vault+" no está vacía, pero no contiene un repositorio")
	}
	return m
}

// confirmarAlmacenNuevo exige escribir NUEVO antes de crear un almacén (o un
// primer snapshot vacío) cuando hay indicios de que ya existía uno. Sin
// terminal no se puede confirmar: se niega.
func confirmarAlmacenNuevo(vault string, motivos []string) error {
	fmt.Fprintln(os.Stderr, "⚠ No veo un almacén con datos en", vault, "y aun así:")
	for _, m := range motivos {
		fmt.Fprintln(os.Stderr, "   ·", m)
	}
	fmt.Fprintln(os.Stderr, "  Si ya tenías datos, lo más probable es que pCloud Drive no esté montado, no haya")
	fmt.Fprintln(os.Stderr, "  iniciado sesión o no haya terminado de sincronizar. Crear ahora un almacén vacío")
	fmt.Fprintln(os.Stderr, "  NO borra el otro, pero `up` arrancaría un Flowsint vacío y podría liar la sincronización.")
	fmt.Fprint(os.Stderr, "  Escribe NUEVO para crear un almacén vacío de todas formas (cualquier otra cosa cancela): ")
	if passphrase.ReadLine() != "NUEVO" {
		return fmt.Errorf("cancelado: no se ha creado nada. Comprueba que pCloud está montado y sincronizado y repite")
	}
	return nil
}

// finishInit ofrece recordar la frase en el llavero. Solo si NO queda en el
// llavero se deja una copia en tmpfs (0600) para que el primer `up` de este
// arranque no la vuelva a pedir; se borra con el directorio de ejecución al
// cerrar la sesión o al apagar. Con llavero no hace falta tener la frase en
// claro en RAM sin ninguna sesión abierta.
func finishInit(runDir, pass string) error {
	pf := filepath.Join(runDir, "passphrase")
	if save, _ := passphrase.AskSaveKeyring(); save {
		if err := passphrase.SaveKeyring(pass); err == nil {
			_ = os.Remove(pf)
			fmt.Println("✔ frase recordada en el llavero del sistema (Secret Service)")
			return nil
		} else {
			fmt.Fprintln(os.Stderr, "aviso: no se pudo guardar en el llavero:", err)
		}
	}
	if err := os.WriteFile(pf, []byte(pass), 0o600); err != nil {
		return err
	}
	fmt.Println("✔ frase de paso en tmpfs (0600) hasta el próximo `up`/apagado")
	return nil
}

func init() { initCmd.Flags().StringVar(&initVault, "vault", "", "ruta del almacén (pCloud)") }
