import { RemovalPolicy } from 'aws-cdk-lib';
import { Stage } from '../config/schema';

// Stateful resources are retained outside dev; autoDeleteObjects is for dev only.
export function removalPolicyFor(stage: Stage): RemovalPolicy {
  return stage === 'dev' ? RemovalPolicy.DESTROY : RemovalPolicy.RETAIN;
}

export const autoDeleteObjectsFor = (stage: Stage): boolean => stage === 'dev';
