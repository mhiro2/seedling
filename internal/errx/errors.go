package errx

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	ErrBlueprintNotFound  = errors.New("seedling: blueprint not found")
	ErrRelationNotFound   = errors.New("seedling: relation not found")
	ErrFieldNotFound      = errors.New("seedling: field not found")
	ErrCycleDetected      = errors.New("seedling: cycle detected in dependency graph")
	ErrTypeMismatch       = errors.New("seedling: type mismatch")
	ErrInsertFailed       = errors.New("seedling: insert failed")
	ErrDeleteFailed       = errors.New("seedling: delete failed")
	ErrDeleteNotDefined   = errors.New("seedling: delete not defined")
	ErrDuplicateBlueprint = errors.New("seedling: duplicate blueprint")
	ErrInvalidOption      = errors.New("seedling: invalid option")
	ErrTooManyNodes       = errors.New("seedling: plan exceeds its node limit")
)

func BlueprintNotFound(name string) error {
	return fmt.Errorf("%w: %q", ErrBlueprintNotFound, name)
}

func TypeMismatch(field, expected, got string) error {
	return fmt.Errorf("%w: field %q expects %s but got %s", ErrTypeMismatch, field, expected, got)
}

// InsertFailed reports a failed Insert or InsertBatch call. paths holds the
// relation path of every record the call was given, in the order passed.
func InsertFailed(blueprint string, paths []string, err error) error {
	return &InsertFailedError{
		blueprint: blueprint,
		paths:     paths,
		err:       err,
	}
}

func DeleteFailed(blueprint string, err error) error {
	return &DeleteFailedError{
		blueprint: blueprint,
		err:       err,
	}
}

func DeleteNotDefined(blueprint string) error {
	return fmt.Errorf("%w: blueprint %q has no Delete or DeleteBatch function; define one to use Cleanup", ErrDeleteNotDefined, blueprint)
}

func TooManyNodes(limit int) error {
	return fmt.Errorf("%w: MaxNodes(%d) allows at most %d planned records; raise the limit or narrow the relations the plan expands", ErrTooManyNodes, limit, limit)
}

func DuplicateBlueprint(name string) error {
	return fmt.Errorf("%w: %q", ErrDuplicateBlueprint, name)
}

func CycleDetected(nodeIDs []string) error {
	return fmt.Errorf("%w: nodes %v", ErrCycleDetected, nodeIDs)
}

// RelationCycle reports a cycle discovered while expanding a blueprint's
// relations, where path is the chain of blueprints visited before the
// expansion returned to an already-active blueprint. A required self- or
// mutual reference produces an infinite chain, so it must be modelled as an
// Optional relation (a nullable FK) instead.
func RelationCycle(path []string) error {
	return fmt.Errorf(
		"%w: relation chain revisits blueprint %q (path: %s); self/mutual references must be Optional to avoid an infinite required chain",
		ErrCycleDetected, path[len(path)-1], strings.Join(path, " -> "),
	)
}

func FieldNotFoundWithHint(typeName, field string, available []string) error {
	return fmt.Errorf("%w: field %q on type %q; available fields: %v", ErrFieldNotFound, field, typeName, available)
}

func RelationNotFoundWithHint(blueprint, relation string, available []string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q; available relations: %v", ErrRelationNotFound, relation, blueprint, available)
}

func UseAndRefConflict(blueprint, relation string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q has both Use and Ref; remove one to resolve the conflict", ErrInvalidOption, relation, blueprint)
}

func BoundRelationOverride(blueprint, relation, parent, option string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q is bound to the %q record that creates it through has-many, so %s cannot replace or configure it; remove the %s", ErrInvalidOption, relation, blueprint, parent, option, option)
}

func UseAndWhenConflict(blueprint, relation string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q has both Use and When; a Use'd relation is always bound, so remove the When", ErrInvalidOption, relation, blueprint)
}

func OmitAndUseConflict(blueprint, relation string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q has both Omit and Use", ErrInvalidOption, relation, blueprint)
}

func OmitAndRefConflict(blueprint, relation string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q has both Omit and Ref", ErrInvalidOption, relation, blueprint)
}

func OmitAndWhenConflict(blueprint, relation string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q has both Omit and When", ErrInvalidOption, relation, blueprint)
}

func OmitRequiredRelation(blueprint, relation string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q is required but was Omit'd", ErrInvalidOption, relation, blueprint)
}

func OnlyExcludesConfigured(blueprint, relation, option string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q is configured with %s but excluded by Only; add %q to Only or drop the %s", ErrInvalidOption, relation, blueprint, option, relation, option)
}

func SetOnFKField(blueprint, field, relation string) error {
	return fmt.Errorf("%w: field %q on blueprint %q is the FK for relation %q and will be overwritten by the executor; use Use(%q, ...) instead", ErrInvalidOption, field, blueprint, relation, relation)
}

func UseOnNonBelongsTo(blueprint, relation, kind string) error {
	return fmt.Errorf("%w: relation %q on blueprint %q is %s; Use is only supported for belongs_to relations and, with a slice of existing records, many_to_many relations", ErrInvalidOption, relation, blueprint, kind)
}

func UseTypeMismatch(relation, expected, got string) error {
	return fmt.Errorf("%w: Use(%q) expects type %s but got %s", ErrTypeMismatch, relation, expected, got)
}

// InsertFailedError wraps ErrInsertFailed with the blueprint name and the
// original insert callback error. Use errors.As to extract the blueprint name:
//
//	var ife *errx.InsertFailedError
//	if errors.As(err, &ife) {
//	    log.Printf("blueprint %s failed", ife.Blueprint())
//	}
type InsertFailedError struct {
	blueprint string
	paths     []string
	err       error
}

// Blueprint returns the name of the blueprint whose Insert callback failed.
func (e *InsertFailedError) Blueprint() string { return e.blueprint }

// Path returns the relation path from the root record to the record whose
// Insert callback failed, such as task.project.company. For a failed
// InsertBatch call it is the path of the first record of the batch; Paths
// returns them all.
func (e *InsertFailedError) Path() string {
	if len(e.paths) == 0 {
		return ""
	}
	return e.paths[0]
}

// Paths returns the relation paths of every record the failed callback was
// given: one for Insert, the whole batch for InsertBatch.
func (e *InsertFailedError) Paths() []string { return slices.Clone(e.paths) }

func (e *InsertFailedError) Error() string {
	if len(e.paths) > 1 {
		return fmt.Sprintf("%s: blueprint %q batch of %d at %s: %v", ErrInsertFailed, e.blueprint, len(e.paths), strings.Join(e.paths, ", "), e.err)
	}
	path := e.Path()
	if path == "" || path == e.blueprint {
		return fmt.Sprintf("%s: blueprint %q: %v", ErrInsertFailed, e.blueprint, e.err)
	}
	return fmt.Sprintf("%s: blueprint %q at %s: %v", ErrInsertFailed, e.blueprint, path, e.err)
}

func (e *InsertFailedError) Unwrap() []error {
	return []error{e.err, ErrInsertFailed}
}

// DeleteFailedError wraps ErrDeleteFailed with the blueprint name and the
// original delete callback error. Use errors.As to extract the blueprint name:
//
//	var dfe *errx.DeleteFailedError
//	if errors.As(err, &dfe) {
//	    log.Printf("blueprint %s failed", dfe.Blueprint())
//	}
type DeleteFailedError struct {
	blueprint string
	err       error
}

// Blueprint returns the name of the blueprint whose Delete callback failed.
func (e *DeleteFailedError) Blueprint() string { return e.blueprint }

func (e *DeleteFailedError) Error() string {
	return fmt.Sprintf("%s: blueprint %q: %v", ErrDeleteFailed, e.blueprint, e.err)
}

func (e *DeleteFailedError) Unwrap() []error {
	return []error{e.err, ErrDeleteFailed}
}
