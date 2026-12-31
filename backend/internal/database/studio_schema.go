package database

import (
	"errors"
	"fmt"
	"time"

	"yingce/backend/internal/model"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
)

// The Studio baseline never replays the retired account and commercial migrations.
const CurrentStudioSchemaVersion int64 = 116

var studioMigrations = []migration{
	{version: 98, name: "studio_platform_identity", checksum: "sha256:studio-platform-identity-v98-20261118"},
	{version: 99, name: "studio_platform_storage", checksum: "sha256:studio-platform-storage-v99-20261118"},
	{version: 100, name: "studio_platform_commercial_fields", checksum: "sha256:studio-platform-commercial-fields-v100-20261118"},
	{version: 101, name: "studio_material_binding_command", checksum: "sha256:studio-material-binding-command-v101-20261118"},
	{version: 102, name: "studio_team_canvas_scope", checksum: "sha256:studio-team-canvas-scope-v102-20261123"},
	{version: 103, name: "studio_native_workspaces", checksum: "sha256:studio-native-workspaces-v103-20261201"},
	{version: 104, name: "studio_native_drama_features", checksum: "sha256:studio-native-drama-features-v104-20261202"},
	{version: 105, name: "studio_drama_editor_commands", checksum: "sha256:studio-drama-editor-commands-v105-20261203"},
	{version: 106, name: "studio_drama_duplicate_names", checksum: "sha256:studio-drama-duplicate-names-v106-20261204"},
	{version: 107, name: "studio_suite_source_slots", checksum: "sha256:studio-suite-source-slots-v107-20261206"},
	{version: 108, name: "studio_suite_main_canvas_handoff", checksum: "sha256:studio-suite-main-canvas-handoff-v108-20261206"},
	{version: 109, name: "studio_suite_candidate_delivery", checksum: "sha256:studio-suite-candidate-delivery-v109-20261206"},
	{version: 110, name: "shared_workspace_projects", checksum: "sha256:shared-workspace-projects-v110-20261207"},
	{version: 111, name: "drama_episode_asset_preparation", checksum: "sha256:drama-episode-asset-preparation-v111-20261209"},
	{version: 112, name: "drama_media_retry_policy", checksum: "sha256:drama-media-retry-policy-v112-20261209"},
	{version: 113, name: "drama_step_execution", checksum: "sha256:drama-step-execution-v113-20261210"},
	{version: 114, name: "drama_native_assets", checksum: "sha256:drama-native-assets-v114-20261211"},
	{version: 115, name: "studio_recreations", checksum: "sha256:studio-recreations-v115-20261214"},
	{version: 116, name: "material_project_sync", checksum: "sha256:material-project-sync-v116-20261215"},
}

var retiredStudioCommercialColumns = map[string][]string{
	"tasks":                {"billing_order_id", "authorized_charge_microcredits"},
	"api_call_logs":        {"billing_order_id"},
	"ecommerce_agent_runs": {"billing_order_id", "unit_microcredits"},
	"drama_productions":    {"budget_microcredits", "spent_microcredits"},
	"drama_jobs":           {"cost_microcredits"},
	"creation_submissions": {"price_signature"},
}

func StudioModels() []any {
	return []any{
		&model.StudioRecreation{},
		&model.SuiteAdoption{},
		&model.SuiteCandidate{}, &model.SuiteOutbox{}, &model.SuiteInbox{},
		&model.SuiteCanvasBinding{}, &model.SuiteHandoff{}, &model.SuiteEntryTicket{},
		&model.DramaCommand{},
		&model.CloudAgentExecution{},
		&model.UploadReservation{},
		&model.CloudAgentPiSession{},
		&model.CloudAgentEventRecord{},
		&model.CloudAgentMessageRecord{},
		&model.CloudAgentCanvasMutation{},
		&model.CloudAgentResourceLease{},
		&model.CloudAgentGeminiCache{},
		&model.AgentProfile{},
		&model.AgentLesson{},
		&model.AgentMemorySetting{},
		&model.AgentMemoryProposal{},
		&model.AgentMemoryRevision{},
		&model.AgentMemoryDocument{},
		&model.AgentMemoryDocumentRevision{},
		&model.IDSequence{},
		&model.ApiCallLog{},
		&model.AdminAuditEvent{},
		&model.UserDailyActivity{},
		&model.SystemSetting{},
		&model.Skill{},
		&model.SkillLibraryCategory{},
		&model.SkillVersion{},
		&model.SkillFile{},
		&model.UserSkillState{},
		&model.BuiltinSkillTombstone{},
		&model.Tool{},
		&model.ToolFavorite{},
		&model.Resource{},
		&model.ResourceDeletionJob{},
		&model.Asset{},
		&model.AssetFolder{},
		&model.ProjectAssetLink{},
		&model.ProjectAssetFolder{},
		&model.ProjectAssetCandidate{},
		&model.AssetVersion{},
		&model.AssetRepresentation{},
		&model.VoiceProfile{},
		&model.CharacterVoiceBinding{},
		&model.Project{},
		&model.EcommerceProject{},
		&model.EcommerceRound{},
		&model.EcommerceKnowledgeSource{},
		&model.EcommerceKnowledgeEntry{},
		&model.EcommerceCreativeRecommendation{},
		&model.EcommerceAgentAnalysis{},
		&model.EcommerceAgentRun{},
		&model.EcommerceAgentPage{},
		&model.EcommerceAgentCanvasVersion{},
		&model.StyleProfile{},
		&model.ProjectUnit{},
		&model.CanvasUnitLink{},
		&model.Shot{},
		&model.ShotRevision{},
		&model.ShotArtifact{},
		&model.ShotAssetReference{},
		&model.WorkflowTemplateVersion{},
		&model.WorkflowInstance{},
		&model.WorkflowStepInstance{},
		&model.WorkflowStepTask{},
		&model.ProductionTaskLink{},
		&model.CanvasProject{},
		&model.CanvasSnapshot{},
		&model.CanvasSnapshotResource{},
		&model.CanvasMutationReceipt{},
		&model.CanvasEditLease{},
		&model.WorkbenchTool{},
		&model.WorkbenchPreset{},
		&model.PoseLibrarySource{},
		&model.PoseLibraryItem{},
		&model.InspirationFeedEntry{},
		&model.CanvasShare{},
		&model.PromptTemplate{},
		&model.UserPromptCustomization{},
		&model.Task{},
		&model.CreationRun{},
		&model.CreationSubmission{},
		&model.TaskTextDelta{},
		&model.TaskLog{},
		&model.Result{},
		&model.DramaProduction{},
		&model.DramaCast{},
		&model.DramaEpisode{},
		&model.DramaShot{},
		&model.DramaTake{},
		&model.DramaSegment{},
		&model.DramaJob{},
		&model.DramaSettingsPreset{},
		&model.SkillCurationSetting{},
		&model.SkillCurationCategory{},
		&model.SkillCurationAssignment{},
		&model.SkillCurationRoot{},
		&model.SkillCurationRootAssignment{},
		&model.StudioMaterialUpload{},
		&model.StudioMaterialReference{},
		&model.StudioMaterialProject{},
		&model.StudioExecution{},
		&model.StudioMaterialAuthority{},
		&model.StudioMediaAction{},
		&model.StudioMediaActionAlias{},
	}
}

func MigrateStudioSchema(db *gorm.DB) error {
	if db.Dialector.Name() != "postgres" {
		return errors.New("Studio requires PostgreSQL")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", postgresSchemaMigrationLockID).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&schemaMigration{}) {
			var count int64
			if err := tx.Model(&schemaMigration{}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				status, err := ReadStudioSchemaStatus(tx)
				if err != nil {
					return err
				}
				if status.Current == 98 {
					if err := migrateStudioPlatformStorage(tx); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[1]); err != nil {
						return err
					}
				}
				if status.Current < 100 {
					if tx.Migrator().HasColumn("creation_submissions", "price_signature") {
						if err := tx.Migrator().RenameColumn("creation_submissions", "price_signature", "configuration_signature"); err != nil {
							return err
						}
					}
					for table, columns := range retiredStudioCommercialColumns {
						for _, column := range columns {
							if tx.Migrator().HasColumn(table, column) {
								if err := tx.Migrator().DropColumn(table, column); err != nil {
									return err
								}
							}
						}
					}
					if err := recordStudioMigration(tx, studioMigrations[2]); err != nil {
						return err
					}
				}
				if status.Current < 101 {
					if !tx.Migrator().HasColumn(&model.StudioMaterialReference{}, "BindingCommandID") {
						if err := tx.Migrator().AddColumn(&model.StudioMaterialReference{}, "BindingCommandID"); err != nil {
							return err
						}
					}
					if err := recordStudioMigration(tx, studioMigrations[3]); err != nil {
						return err
					}
				}
				if status.Current < 102 {
					for _, column := range []struct {
						table any
						field string
					}{
						{&model.CanvasProject{}, "PlatformWorkspaceID"}, {&model.CanvasProject{}, "CreatorUserID"},
						{&model.CanvasMutationReceipt{}, "ActorUserID"}, {&model.CanvasMutationReceipt{}, "MembershipGeneration"},
					} {
						if !tx.Migrator().HasColumn(column.table, column.field) {
							if err := tx.Migrator().AddColumn(column.table, column.field); err != nil {
								return err
							}
						}
					}
					if err := recordStudioMigration(tx, studioMigrations[4]); err != nil {
						return err
					}
				}
				if status.Current < 103 {
					if err := tx.AutoMigrate(&model.EcommerceProject{}, &model.EcommerceRound{}, &model.DramaEpisode{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[5]); err != nil {
						return err
					}
				}
				if status.Current < 104 {
					if err := tx.AutoMigrate(&model.DramaProduction{}, &model.DramaCast{}, &model.DramaEpisode{}, &model.DramaSegment{}, &model.DramaTake{}, &model.DramaJob{}, &model.DramaSettingsPreset{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[6]); err != nil {
						return err
					}
				}
				if status.Current < 105 {
					if err := tx.AutoMigrate(&model.DramaCommand{}, &model.DramaJob{}, &model.StudioExecution{}); err != nil {
						return err
					}
					if !tx.Migrator().HasColumn(&model.ProjectUnit{}, "Revision") {
						if err := tx.Migrator().AddColumn(&model.ProjectUnit{}, "Revision"); err != nil {
							return err
						}
					}
					if err := recordStudioMigration(tx, studioMigrations[7]); err != nil {
						return err
					}
				}
				if status.Current < 106 {
					if err := migrateStudioDramaDuplicateNames(tx); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[8]); err != nil {
						return err
					}
				}
				if status.Current < 107 {
					if err := tx.AutoMigrate(&model.DramaShot{}, &model.EcommerceProject{}, &model.SuiteAdoption{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[9]); err != nil {
						return err
					}
				}
				if status.Current < 108 {
					if err := tx.AutoMigrate(&model.SuiteCanvasBinding{}, &model.SuiteHandoff{}, &model.SuiteEntryTicket{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[10]); err != nil {
						return err
					}
				}
				if status.Current < 109 {
					if err := tx.AutoMigrate(&model.SuiteCandidate{}, &model.SuiteOutbox{}, &model.SuiteInbox{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[11]); err != nil {
						return err
					}
				}
				if status.Current < 110 {
					if err := migrateSharedWorkspaceProjects(tx); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[12]); err != nil {
						return err
					}
				}
				if status.Current < 111 {
					if err := tx.AutoMigrate(&model.DramaEpisode{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[13]); err != nil {
						return err
					}
				}
				if status.Current < 112 {
					if err := tx.AutoMigrate(&model.DramaJob{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[14]); err != nil {
						return err
					}
				}
				if status.Current < 113 {
					if err := migrateDramaStepExecution(tx); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[15]); err != nil {
						return err
					}
				}
				if status.Current < 114 {
					if err := migrateDramaNativeAssets(tx); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[16]); err != nil {
						return err
					}
				}
				if status.Current < 115 {
					if err := tx.AutoMigrate(&model.StudioRecreation{}); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[17]); err != nil {
						return err
					}
				}
				if status.Current < 116 {
					if err := migrateMaterialProjectSync(tx); err != nil {
						return err
					}
					if err := recordStudioMigration(tx, studioMigrations[18]); err != nil {
						return err
					}
				}
				return RequireStudioSchemaVersion(tx)
			}
		}
		// An unversioned database can still contain account mappings. Its data
		// must go through the explicit reset and reference-release workflow.
		tables, err := tx.Migrator().GetTables()
		if err != nil {
			return err
		}
		for _, table := range tables {
			if table != "schema_migrations" {
				return errors.New("旧 Studio 数据需要先完成引用释放与显式清理，请使用新数据库或执行清理流程")
			}
		}
		if err := tx.AutoMigrate(&schemaMigration{}); err != nil {
			return err
		}
		if err := tx.AutoMigrate(StudioModels()...); err != nil {
			return err
		}
		for _, initialize := range []func(*gorm.DB) error{initializeStudioIndexes, migrateSkillCuration, migrateSkillCurationRoots, migrateCanvasAgentActivityIndexes, migrateMaterialProjectSync} {
			if err := initialize(tx); err != nil {
				return err
			}
		}
		for _, migration := range studioMigrations {
			if err := recordStudioMigration(tx, migration); err != nil {
				return err
			}
		}
		return nil
	})
}

// Shared projects replace transport bindings. No test-only peer identities or
// copied databases are backfilled: development fixtures are recreated explicitly.
func migrateSharedWorkspaceProjects(db *gorm.DB) error {
	for _, column := range []struct {
		model any
		field string
	}{
		{&model.Project{}, "PlatformWorkspaceID"},
		{&model.Project{}, "HomeSite"},
		{&model.Project{}, "MainCanvasID"},
		{&model.Asset{}, "HomeSite"},
		{&model.StudioMaterialAuthority{}, "Product"},
		{&model.StudioMaterialReference{}, "Product"},
		{&model.StudioMaterialUpload{}, "Product"},
		{&model.Task{}, "PlatformProduct"},
	} {
		if !db.Migrator().HasColumn(column.model, column.field) {
			if err := db.Migrator().AddColumn(column.model, column.field); err != nil {
				return err
			}
		}
	}
	if db.Migrator().HasIndex(&model.Project{}, "idx_projects_unique_name") {
		// PostgreSQL requires an identifier here. The dialect's DropIndex
		// emits CURRENT_SCHEMA()."index", which is not valid DDL.
		var schema string
		if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil {
			return err
		}
		index := pgx.Identifier{schema, "idx_projects_unique_name"}.Sanitize()
		if err := db.Exec("DROP INDEX " + index).Error; err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(&model.Project{}, &model.Asset{}); err != nil {
		return err
	}
	// Ecommerce's shared header now lives only in projects. No duplicate values
	// remain writable; test datasets are reset rather than copied into headers.
	for _, column := range []string{"name", "status", "created_at", "updated_at"} {
		if db.Migrator().HasColumn("ecommerce_projects", column) {
			if err := db.Exec("ALTER TABLE ecommerce_projects DROP COLUMN " + column).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateStudioDramaDuplicateNames(db *gorm.DB) error {
	if !db.Migrator().HasIndex(&model.Project{}, "idx_projects_unique_name") {
		if err := db.Migrator().CreateIndex(&model.Project{}, "idx_projects_unique_name"); err != nil {
			return err
		}
	}
	if db.Migrator().HasIndex(&model.Project{}, "idx_projects_user_name") {
		return db.Exec("DROP INDEX idx_projects_user_name").Error
	}
	return nil
}

func recordStudioMigration(tx *gorm.DB, applied migration) error {
	return tx.Create(&schemaMigration{Version: applied.version, Name: applied.name, Checksum: applied.checksum, AppliedAt: time.Now().UTC()}).Error
}

func migrateStudioPlatformStorage(tx *gorm.DB) error {
	for _, table := range []string{"resources", "resource_deletion_jobs"} {
		var external int64
		if err := tx.Table(table).Where("COALESCE(provider, '') NOT IN ('', 'local', 'platform')").Count(&external).Error; err != nil {
			return err
		}
		if external > 0 {
			return fmt.Errorf("%s 仍有独立对象存储记录，须先完成原对象清理", table)
		}
		for _, column := range []string{"endpoint", "bucket", "storage_setting_id"} {
			if !tx.Migrator().HasColumn(table, column) {
				continue
			}
			if err := tx.Table(table).Where(column + " <> ''").Count(&external).Error; err != nil {
				return err
			}
			if external > 0 {
				return fmt.Errorf("%s.%s 仍有独立对象存储位置，须先完成原对象清理", table, column)
			}
			if err := tx.Migrator().DropColumn(table, column); err != nil {
				return err
			}
		}
	}
	return nil
}

func ReadStudioSchemaStatus(db *gorm.DB) (SchemaStatus, error) {
	status := SchemaStatus{Expected: CurrentStudioSchemaVersion}
	if db.Dialector.Name() != "postgres" {
		return status, errors.New("Studio requires PostgreSQL")
	}
	if !db.Migrator().HasTable(&schemaMigration{}) {
		return status, nil
	}
	if err := db.Model(&schemaMigration{}).Select("COALESCE(MAX(version), 0)").Scan(&status.Current).Error; err != nil {
		return status, err
	}
	var rows []schemaMigration
	if err := db.Order("version").Find(&rows).Error; err != nil {
		return status, err
	}
	for index, row := range rows {
		if index >= len(studioMigrations) || row.Version != studioMigrations[index].version {
			return status, errors.New("Studio 包含未知或缺失的迁移记录")
		}
		if err := validateMigrationRecord(row, studioMigrations[index]); err != nil {
			return status, err
		}
	}
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return status, err
	}
	retired := make(map[string]bool, len(retiredStudioTables))
	for _, table := range retiredStudioTables {
		retired[table] = true
	}
	for _, table := range tables {
		if retired[table] || table == "studio_reset_releases" {
			return status, fmt.Errorf("Studio 数据库仍包含退出表 %s，必须完成显式清理", table)
		}
	}
	status.Ready = status.Current == status.Expected && len(rows) == len(studioMigrations)
	if status.Ready {
		for table, columns := range retiredStudioCommercialColumns {
			for _, column := range columns {
				if db.Migrator().HasColumn(table, column) {
					return status, fmt.Errorf("Studio 数据库仍包含退出字段 %s.%s", table, column)
				}
			}
		}
		for _, table := range []string{"resources", "resource_deletion_jobs"} {
			for _, column := range []string{"endpoint", "bucket", "storage_setting_id"} {
				if db.Migrator().HasColumn(table, column) {
					return status, fmt.Errorf("Studio 数据库仍包含退出字段 %s.%s", table, column)
				}
			}
		}
	}
	return status, nil
}

func RequireStudioSchemaVersion(db *gorm.DB) error {
	status, err := ReadStudioSchemaStatus(db)
	if err != nil {
		return err
	}
	if !status.Ready {
		return fmt.Errorf("Studio 数据库结构不匹配，当前 %d，要求 %d。旧身份数据须完成引用释放并显式清理，旧制品不能用于此数据库", status.Current, status.Expected)
	}
	return nil
}
