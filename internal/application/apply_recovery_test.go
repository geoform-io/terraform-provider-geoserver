package application_test

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/application"
	"github.com/geoform-io/terraform-provider-geoserver/internal/domain/datastore"
	"github.com/geoform-io/terraform-provider-geoserver/internal/domain/layer"
	"github.com/geoform-io/terraform-provider-geoserver/internal/domain/layergroup"
	"github.com/geoform-io/terraform-provider-geoserver/internal/domain/style"
	"github.com/geoform-io/terraform-provider-geoserver/internal/infrastructure/memory"
)

// fullDesired declara dos datastores, estilos, capas con estilo y un grupo:
// suficiente para que el orden de las operaciones importe.
func fullDesired() application.Desired {
	pg := datastore.PostGIS{Host: "db", Database: "geo", User: "u", Password: "p"}
	d := desired()
	d.Datastores = append(d.Datastores, datastore.Datastore{Workspace: "demo", Name: "pg2", PostGIS: pg})
	d.Styles = []style.Style{
		{Workspace: "demo", Name: "rojo", SLD: sldA},
		{Workspace: "demo", Name: "azul", SLD: sldB},
	}
	d.Layers = []layer.Layer{
		{Workspace: "demo", Store: "pg", Name: "cities", Title: "Ciudades", SRS: "EPSG:4326", Style: "rojo"},
		{Workspace: "demo", Store: "pg2", Name: "roads", Title: "Carreteras", SRS: "EPSG:4326", Style: "azul"},
	}
	d.LayerGroups = []layergroup.Group{{Workspace: "demo", Name: "base", Layers: []string{"cities", "roads"}}}
	return d
}

// snapshot resume qué existe en el store, para comparar estados.
func snapshot(s *memory.Store) []string {
	var out []string
	for k := range s.Workspaces {
		out = append(out, "workspace "+k)
	}
	for k := range s.Datastores {
		out = append(out, "datastore "+k)
	}
	for k := range s.Styles {
		out = append(out, "style "+k)
	}
	for k := range s.Layers {
		out = append(out, "layer "+k)
	}
	for k := range s.LayerGroups {
		out = append(out, "layergroup "+k)
	}
	sort.Strings(out)
	return out
}

// TestApply_RecoversFromFailureAtEveryStep provoca un fallo en cada escritura
// posible de un apply y comprueba que:
//   - Apply se detiene en ese cambio y lo anterior queda aplicado (y solo eso);
//   - volver a planificar propone exactamente el resto (nada de lo ya aplicado);
//   - un segundo apply sin fallo converge a un plan vacío y al mismo estado
//     final que un apply que no falla.
func TestApply_RecoversFromFailureAtEveryStep(t *testing.T) {
	ctx := context.Background()

	// Referencia: apply sin fallos.
	ref := memory.New()
	rr := newStyledReconciler(ref)
	refPlan := mustPlan(t, rr, fullDesired(), false)
	if err := rr.Apply(ctx, refPlan, nil); err != nil {
		t.Fatal(err)
	}
	wantState := snapshot(ref)
	ops := append([]string(nil), ref.Writes...)
	if len(ops) < 6 {
		t.Fatalf("escenario demasiado pequeño: %v", ops)
	}

	for i, op := range ops {
		t.Run(op, func(t *testing.T) {
			s := memory.New()
			r := newStyledReconciler(s)
			plan := mustPlan(t, r, fullDesired(), false)
			s.FailOn = op

			var done []string
			err := r.Apply(ctx, plan, func(c application.Change) { done = append(done, string(c.Action)+" "+string(c.Kind)+" "+c.Address) })
			if err == nil {
				t.Fatalf("se esperaba el error simulado en %q", op)
			}
			if len(done) != i {
				t.Fatalf("aplicados %d cambios antes del fallo, se esperaban %d (%v)", len(done), i, done)
			}

			// El nuevo plan es exactamente el resto: el cambio fallido y los siguientes.
			s.FailOn = ""
			s.Writes = nil
			replan := mustPlan(t, r, fullDesired(), false)
			wantRest := changes(refPlan)[i:]
			if got := changes(replan); !reflect.DeepEqual(got, wantRest) {
				t.Fatalf("plan tras el fallo:\n got %v\nwant %v", got, wantRest)
			}

			if err := r.Apply(ctx, replan, nil); err != nil {
				t.Fatalf("segundo apply: %v", err)
			}
			if p := mustPlan(t, r, fullDesired(), true); p.HasChanges() {
				t.Fatalf("no converge: quedan %v", changes(p))
			}
			if got := snapshot(s); !reflect.DeepEqual(got, wantState) {
				t.Fatalf("estado final distinto:\n got %v\nwant %v", got, wantState)
			}
		})
	}
}

// TestPrune_FailureNeverDeletesDeclaredResources: el estado actual tiene
// recursos sobrantes; con --prune se provoca un fallo en cada borrado (y en
// cada alta) y se comprueba que nunca se pierde nada de lo declarado y que el
// reintento converge.
func TestPrune_FailureNeverDeletesDeclaredResources(t *testing.T) {
	ctx := context.Background()

	// Estado inicial: lo declarado + extras (otro datastore con capa, estilo y grupo).
	seed := func() (*memory.Store, *application.Reconciler) {
		s := memory.New()
		r := newStyledReconciler(s)
		big := fullDesired()
		big.Datastores = append(big.Datastores, datastore.Datastore{Workspace: "demo", Name: "extra",
			PostGIS: datastore.PostGIS{Host: "db", Database: "geo", User: "u", Password: "p"}})
		big.Styles = append(big.Styles, style.Style{Workspace: "demo", Name: "verde", SLD: sldA})
		big.Layers = append(big.Layers, layer.Layer{Workspace: "demo", Store: "extra", Name: "old", Title: "Old", SRS: "EPSG:4326", Style: "verde"})
		big.LayerGroups = append(big.LayerGroups, layergroup.Group{Workspace: "demo", Name: "viejo", Layers: []string{"old"}})
		if err := r.Apply(ctx, mustPlan(t, r, big, false), nil); err != nil {
			t.Fatal(err)
		}
		s.Writes = nil
		return s, r
	}
	// Se cambia además un estilo declarado para que el plan mezcle updates y deletes.
	want := func() application.Desired {
		d := fullDesired()
		d.Styles[0].SLD = sldB
		return d
	}

	ref, rr := seed()
	refPlan := mustPlan(t, rr, want(), true)
	if err := rr.Apply(ctx, refPlan, nil); err != nil {
		t.Fatal(err)
	}
	wantState := snapshot(ref)
	ops := append([]string(nil), ref.Writes...)
	if len(ops) < 4 {
		t.Fatalf("escenario demasiado pequeño: %v", ops)
	}

	declared := []string{"workspace demo", "datastore demo/pg", "datastore demo/pg2", "style demo/rojo", "style demo/azul",
		"layer demo/pg/cities", "layer demo/pg2/roads", "layergroup demo/base"}

	for i, op := range ops {
		t.Run(op, func(t *testing.T) {
			s, r := seed()
			plan := mustPlan(t, r, want(), true)
			s.FailOn = op
			if err := r.Apply(ctx, plan, nil); err == nil {
				t.Fatalf("se esperaba el error simulado en %q", op)
			}
			// Invariante de seguridad: aunque el apply se corte, lo declarado sigue existiendo
			// (nunca se borra ni se deja a medias nada que el fichero declara).
			have := map[string]bool{}
			for _, k := range snapshot(s) {
				have[k] = true
			}
			for _, k := range declared {
				if !have[k] {
					t.Fatalf("tras un fallo en %q falta el recurso declarado %q", op, k)
				}
			}

			s.FailOn = ""
			replan := mustPlan(t, r, want(), true)
			if len(replan.Changes) > len(refPlan.Changes)-i {
				t.Fatalf("el re-plan (%v) propone más cambios que los pendientes (%d)", changes(replan), len(refPlan.Changes)-i)
			}
			if err := r.Apply(ctx, replan, nil); err != nil {
				t.Fatalf("segundo apply: %v", err)
			}
			if p := mustPlan(t, r, want(), true); p.HasChanges() {
				t.Fatalf("no converge: quedan %v", changes(p))
			}
			if got := snapshot(s); !reflect.DeepEqual(got, wantState) {
				t.Fatalf("estado final distinto:\n got %v\nwant %v", got, wantState)
			}
		})
	}
}
