export interface Entry {path:string;name:string;dir:boolean;size:number;modified:number;link:boolean}
export interface SidebarFavorite {path:string;dir:boolean}
export interface SidebarState {version:number;width:number;hidden:boolean;favorites:SidebarFavorite[]}
export interface FavoriteEntriesResult {entries:Entry[];issues:{path:string;error:string}[]}
export interface TextFile {path:string;content:string;version:string}
export interface SizeTask {path:string;status:'queued'|'running'|'succeeded'|'failed';bytes:number;files:number;folders:number;error:string}
export interface SearchIndexBatch {id:string;rootID:string;rootPath:string;reason:string;paths:string[];scopeCount:number;full:boolean;path:string;started:number;elapsed:number;finished:number;status:string;error:string;directories:number;files:number}
export interface SearchIndexRoot {id:string;path:string;fast:boolean;status:string;mode:string;count:number;issueCount:number;error:string;batch:SearchIndexBatch|null}
export interface IndexedFile {rootID:string;path:string;indexedAt:number}
export interface SearchIndexTask {roots:SearchIndexRoot[];history:SearchIndexBatch[];error:string;stopped?:boolean;files?:IndexedFile[]}
export interface Source {path:string;depth:number}
export interface Config {mode?:string;duplicate?:string;sources:Source[];target:string;prefix:boolean;rule:string;separator:string;length:number;pattern:string;unmatched:string;strict:boolean}
export interface Move {source:string;target:string;relative:string;size:number;modified:number;renamed:boolean}
export interface Group {source:string;original:string;name:string;matched:boolean;count:number}
export interface Plan {id:string;revision:number;created:string;config:Config;files:Move[];groups:Group[];existing:Entry[];issues:string[];excluded:string[];bytes:number;groupCount:number;fileCount:number;existingCount:number;renamedCount:number;recoveryFrom?:string}
export interface FileState {source:string;target:string;sha256:string;state:string;error:string;temp:string}
export interface OperationRollback {status:string;total:number;completed:number;error?:string;started:string;finished:string}
export interface RollbackPreview {taskId:string;items:{index:number;current:string;original:string}[];completed:number}
export interface Task {id:string;source?:string;target?:string;searchText?:string;rollbackAvailable?:number;rollback?:OperationRollback;operation?:string;items?:OperationItem[];status:string;phase:string;current:string;error:string;total:number;moved:number;remaining:number;retained:number;unknown:number;before:number;after:number;bytes:number;doneBytes:number;copyBytes:number;directory:string;states:FileState[];started:string;finished:string}
export interface TreeNode {key:string;name:string;dir:boolean;existing:boolean;renamed:boolean;sources:string[];children:TreeNode[];group?:Group[];size?:number}

export interface OperationItem {source:string;target:string;error:string;changed?:boolean;order?:number;rollbackCurrent?:string;rollbackState?:string}
export interface OperationResult {items:OperationItem[]}
export interface GroupEntriesResult extends OperationResult {folder:string}
export interface RenameConfig {mode:'single'|'replace'|'add'|'format';name:string;find:string;replace:string;text:string;format:string;position:'before'|'after';start:number}
export interface RenamePreview {items:OperationItem[];total:number;changed:number;issues:string[]}
export interface DirectoryCreationPlan {id:string;directory:string;items:{path:string;relative:string;line:number;depth:number;existing:boolean;error:string}[];issues:string[];create:number;existing:number}

export interface ArchiveConfig {source:string;target:string;primary:string;secondary:string;dateGranularity:string;recursive:boolean;hidden:boolean;duplicate:string}
export interface ArchivePlan {id:string;config:ArchiveConfig;files:Move[];existing:Entry[];excluded:string[];issues:string[];bytes:number;renamed:number}

export interface ArchiveTypeCategory {name:string;extensions:string}
export interface ArchiveTypeRules {categories:ArchiveTypeCategory[];other:string;noExtension:string}

export interface CompareConfig {left:string;right:string;direction:'left_to_right'|'right_to_left';conflict:'skip'|'keep_both'}
export interface CompareSide {path:string;kind:'file'|'directory'|'excluded';size:number;modifiedNs:string}
export interface CompareRow {relative:string;left:CompareSide|null;right:CompareSide|null;status:string;action:'none'|'copy'|'mkdir'|'skip'|'block';source:string;target:string;reason:string}
export interface CompareSummary {leftFiles:number;rightFiles:number;leftDirectories:number;rightDirectories:number;leftOnly:number;rightOnly:number;same:number;different:number;excluded:number;copyFiles:number;createDirectories:number;skipped:number;copyBytes:number}
export interface ComparePlan {id:string;revision:number;config:CompareConfig;rows:CompareRow[];issues:string[];summary:CompareSummary}
export interface CompareProgress {revision:number;phase:string;entries:number;doneBytes:number;totalBytes:number}
