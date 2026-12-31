export const featureKinds=['archive','compare','directories','merge','extract','structure','search','large'] as const
export type FeatureKind=typeof featureKinds[number]
const requested=new URLSearchParams(location.search).get('feature')
export const featureKind:FeatureKind|undefined=featureKinds.find(kind=>kind===requested)
export interface FeatureContext {platform?:string;kind:FeatureKind;name:string;directory:string;otherDirectory:string;sources:{path:string;depth:number}[];recoveryId:string}
